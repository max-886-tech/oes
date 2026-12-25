package file

import (
	"archive/zip"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"unicode/utf8"

	"oes/client/core"

	"github.com/imroc/req/v3"
	"github.com/shirou/gopsutil/v3/disk"
)

type File struct {
	Name   string `json:"name"`
	Size   uint64 `json:"size"`
	Time   int64  `json:"time"`
	Type   int    `json:"type"` // 0: file, 1: folder, 2: volume
	Attrs  uint32 `json:"attrs,omitempty"`
	IsLink bool   `json:"isLink,omitempty"`
	Free   uint64 `json:"free,omitempty"`
	Fstype string `json:"fstype,omitempty"`
}

const (
	maxTextSize = 2 << 20 // 2 MB
	copyBufSize = 32 << 10
)

const (
	fileAttrDirectory = 0x0010
	fileAttrReparse   = 0x0400
)

var fetchClient = core.HTTP.Clone().DisableAutoReadResponse()

func fileAttrs(info os.FileInfo) uint32 {
	if info == nil {
		return 0
	}
	if data, ok := info.Sys().(*syscall.Win32FileAttributeData); ok && data != nil {
		return data.FileAttributes
	}
	return 0
}

// ListFiles lists a directory, or returns all volumes when path is a root.
func ListFiles(path string) ([]File, error) {
	if path == `` || path == `\` || path == `/` {
		return listVolumes()
	}
	// Normalize drive-only path like "C:" to "C:\".
	if len(path) == 2 && path[1] == ':' {
		path += `\`
	}
	return listFiles(path)
}

func listVolumes() ([]File, error) {
	partitions, err := disk.Partitions(true)
	if err != nil {
		return nil, err
	}
	result := make([]File, 0, len(partitions))
	for _, p := range partitions {
		if p.Mountpoint == `` {
			continue
		}
		var size, free uint64
		if stat, err := disk.Usage(p.Mountpoint); err == nil && stat != nil {
			size = stat.Total
			free = stat.Free
		}
		result = append(result, File{
			Name:   p.Mountpoint,
			Size:   size,
			Type:   2,
			Free:   free,
			Fstype: p.Fstype,
		})
	}
	sort.Slice(result, func(i, j int) bool { return result[i].Name < result[j].Name })
	return result, nil
}

func listFiles(dir string) ([]File, error) {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return nil, err
	}
	result := make([]File, 0, len(entries))
	for _, entry := range entries {
		itemType := 0
		if entry.IsDir() {
			itemType = 1
		}
		info, err := entry.Info()
		if err != nil {
			result = append(result, File{
				Name: entry.Name(),
				Type: itemType,
			})
			continue
		}
		var size uint64
		if !entry.IsDir() {
			size = uint64(info.Size())
		}
		attrs := fileAttrs(info)
		isLink := entry.Type()&os.ModeSymlink != 0 || attrs&fileAttrReparse != 0
		result = append(result, File{
			Name:   entry.Name(),
			Size:   size,
			Time:   info.ModTime().Unix(),
			Type:   itemType,
			Attrs:  attrs,
			IsLink: isLink,
		})
	}
	return result, nil
}

func responseError(action string, resp *req.Response) error {
	if resp == nil {
		return fmt.Errorf(`%s failed: empty response`, action)
	}
	status := resp.Status
	if status == `` {
		status = strconv.Itoa(resp.StatusCode)
	}
	snippet := strings.TrimSpace(resp.String())
	if snippet == `` && resp.Body != nil {
		b, _ := io.ReadAll(io.LimitReader(resp.Body, 4096))
		snippet = strings.TrimSpace(string(b))
	}
	if len(snippet) > 4096 {
		snippet = snippet[:4096]
	}
	if snippet != `` {
		return fmt.Errorf(`%s failed: %s: %s`, action, status, snippet)
	}
	return fmt.Errorf(`%s failed: %s`, action, status)
}

func isSuccessStatus(code int) bool {
	return code >= 200 && code < 300
}

// FetchFile saves a file from the bridge to dir/name using a temp file + rename.
func FetchFile(dir, name, bridge string) error {
	if name == `` || name == `.` || name == `..` || strings.ContainsAny(name, `\/:*?"<>|`) {
		return errors.New(`${i18n|COMMON.INVALID_PARAMETER}`)
	}
	if dir == `` {
		dir = `.`
	}
	dest := filepath.Join(dir, name)
	if st, err := os.Stat(dest); err == nil && st.IsDir() {
		return errors.New(`${i18n|EXPLORER.FILE_OR_DIR_NOT_EXIST}`)
	}

	url := core.GetBaseURL(false) + `/api/bridge/pull`
	resp, err := fetchClient.R().SetQueryParam(`bridge`, bridge).Get(url)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if !isSuccessStatus(resp.StatusCode) {
		return responseError(`fetch`, resp)
	}

	tmp, err := os.CreateTemp(dir, name+`.tmp-*`)
	if err != nil {
		return err
	}
	tmpName := tmp.Name()
	cleanup := true
	defer func() {
		if cleanup {
			_ = tmp.Close()
			_ = os.Remove(tmpName)
		}
	}()

	buf := make([]byte, copyBufSize)
	written, err := io.CopyBuffer(tmp, resp.Body, buf)
	if err != nil {
		return err
	}
	if resp.ContentLength > 0 && resp.Header.Get(`Content-Encoding`) == `` && written != resp.ContentLength {
		return fmt.Errorf(`fetch incomplete: got %d of %d bytes`, written, resp.ContentLength)
	}
	if err := tmp.Sync(); err != nil {
		return err
	}
	if err := tmp.Close(); err != nil {
		return err
	}

	// Preserve existing mode when replacing an existing file.
	if st, err := os.Stat(dest); err == nil && !st.IsDir() {
		if mode := st.Mode().Perm(); mode != 0 {
			_ = os.Chmod(tmpName, mode)
		}
	}

	if err := os.Rename(tmpName, dest); err != nil {
		// Windows rename fails if destination is read-only; clear and retry once.
		_ = os.Chmod(dest, 0666)
		if err2 := os.Rename(tmpName, dest); err2 != nil {
			return err
		}
	}
	cleanup = false
	return nil
}

func isRootPath(p string) bool {
	if p == `` || p == `.` || p == `..` || p == `\` || p == `/` {
		return true
	}
	if len(p) == 2 && p[1] == ':' {
		return true
	}
	if len(p) == 3 && p[1] == ':' && (p[2] == '\\' || p[2] == '/' || p[2] == '.') {
		return true
	}
	if filepath.Dir(p) == p {
		return true
	}
	return false
}

// RemoveFiles removes files/directories after validating every path first.
func RemoveFiles(files []string) error {
	if len(files) == 0 {
		return errors.New(`${i18n|COMMON.INVALID_PARAMETER}`)
	}
	cleaned := make([]string, 0, len(files))
	for _, f := range files {
		c := filepath.Clean(f)
		if isRootPath(c) {
			return errors.New(`${i18n|EXPLORER.FILE_OR_DIR_NOT_EXIST}`)
		}
		cleaned = append(cleaned, c)
	}

	var errs []string
	for _, p := range cleaned {
		if err := removeAllForce(p); err != nil {
			errs = append(errs, fmt.Sprintf(`%s: %v`, p, err))
		}
	}
	if len(errs) > 0 {
		return errors.New(strings.Join(errs, `; `))
	}
	return nil
}

func removeAllForce(target string) error {
	err := os.RemoveAll(target)
	if err == nil {
		return nil
	}
	// Best-effort: clear read-only attributes then retry once.
	_ = filepath.Walk(target, func(p string, info os.FileInfo, walkErr error) error {
		if walkErr != nil || info == nil {
			return nil
		}
		if info.Mode().Perm()&0200 == 0 {
			_ = os.Chmod(p, info.Mode().Perm()|0200)
		}
		return nil
	})
	if err2 := os.RemoveAll(target); err2 == nil {
		return nil
	}
	return err
}

func validateRange(start, end, size int64) (int64, error) {
	if start < 0 || start > size {
		return 0, errors.New(`${i18n|COMMON.INVALID_PARAMETER}`)
	}
	if end == 0 {
		return size - start, nil
	}
	if end > size || end < start {
		return 0, errors.New(`${i18n|EXPLORER.UPLOAD_FAILED}`)
	}
	return end - start, nil
}

// UploadFiles uploads a single file range, or zips directories/multiple items.
func UploadFiles(files []string, bridge string, start, end int64) error {
	if len(files) == 0 {
		return errors.New(`${i18n|COMMON.INVALID_PARAMETER}`)
	}
	if start < 0 {
		return errors.New(`${i18n|COMMON.INVALID_PARAMETER}`)
	}

	stats := make([]os.FileInfo, len(files))
	cleaned := make([]string, len(files))
	for i, f := range files {
		c := filepath.Clean(f)
		if isRootPath(c) {
			return errors.New(`${i18n|COMMON.INVALID_PARAMETER}`)
		}
		st, err := os.Stat(c)
		if err != nil {
			return err
		}
		if !st.IsDir() && !st.Mode().IsRegular() {
			return errors.New(`${i18n|EXPLORER.UPLOAD_FAILED}`)
		}
		stats[i] = st
		cleaned[i] = c
	}
	files = cleaned

	url := core.GetBaseURL(false) + `/api/bridge/push`
	reader, writer := io.Pipe()
	uploadReq := core.HTTP.R()

	var (
		contentLength int64 = -1
		wg            sync.WaitGroup
	)

	if len(files) == 1 && !stats[0].IsDir() {
		size := stats[0].Size()
		length, err := validateRange(start, end, size)
		if err != nil {
			_ = reader.Close()
			_ = writer.Close()
			return err
		}
		uploadReq.SetHeaders(map[string]string{
			`FileName`: stats[0].Name(),
			`FileSize`: strconv.FormatInt(size, 10),
		})
		contentLength = length
		wg.Add(1)
		go func() {
			defer wg.Done()
			if err := streamFileRange(files[0], start, length, writer); err != nil {
				_ = writer.CloseWithError(err)
				return
			}
			_ = writer.Close()
		}()
	} else {
		name := `Archive.zip`
		if len(files) == 1 {
			base := filepath.Base(files[0])
			if base != `` && base != `.` {
				name = base + `.zip`
			}
		}
		uploadReq.SetHeader(`FileName`, name)
		wg.Add(1)
		go func() {
			defer wg.Done()
			if err := writeZip(files, writer); err != nil {
				_ = writer.CloseWithError(err)
				return
			}
			_ = writer.Close()
		}()
	}

	uploadReq.SetBody(reader)
	if contentLength >= 0 {
		uploadReq.RawRequest.ContentLength = contentLength
	}

	resp, err := uploadReq.
		SetQueryParam(`bridge`, bridge).
		Send(`PUT`, url)

	_ = reader.Close()
	wg.Wait()

	if err != nil {
		return err
	}
	if !isSuccessStatus(resp.StatusCode) {
		return responseError(`upload`, resp)
	}
	return nil
}

func streamFileRange(path string, start, length int64, writer *io.PipeWriter) error {
	f, err := os.Open(path)
	if err != nil {
		return err
	}
	defer f.Close()
	if start > 0 {
		if _, err := f.Seek(start, io.SeekStart); err != nil {
			return err
		}
	}
	if length == 0 {
		return nil
	}
	buf := make([]byte, copyBufSize)
	n, err := io.CopyBuffer(writer, io.LimitReader(f, length), buf)
	if err != nil {
		return err
	}
	if n != length {
		return io.ErrUnexpectedEOF
	}
	return nil
}

func uniqueZipName(name string, used map[string]struct{}) string {
	if _, ok := used[name]; !ok {
		return name
	}
	isDir := strings.HasSuffix(name, `/`)
	base := strings.TrimSuffix(name, `/`)
	ext := ``
	if !isDir {
		ext = filepath.Ext(base)
	}
	stem := strings.TrimSuffix(base, ext)
	for i := 1; ; i++ {
		cand := fmt.Sprintf(`%s (%d)%s`, stem, i, ext)
		if isDir {
			cand += `/`
		}
		if _, ok := used[cand]; !ok {
			return cand
		}
	}
}

func buildZipComment(fails []string) string {
	if len(fails) == 0 {
		return ``
	}
	var b strings.Builder
	b.WriteString("Those files could not be archived:\n")
	for _, f := range fails {
		if b.Len()+len(f)+1 > 60000 {
			break
		}
		b.WriteString(f)
		b.WriteByte('\n')
	}
	return b.String()
}

func writeZip(files []string, writer *io.PipeWriter) error {
	zw := zip.NewWriter(writer)
	fails := make([]string, 0)
	used := map[string]struct{}{}
	buf := make([]byte, copyBufSize)

	addDir := func(zipName string, info os.FileInfo) error {
		zipName = strings.TrimSuffix(zipName, `/`) + `/`
		zipName = uniqueZipName(zipName, used)
		hdr := &zip.FileHeader{Name: zipName, Method: zip.Store}
		if info != nil {
			hdr.Modified = info.ModTime()
			hdr.SetMode(info.Mode() | os.ModeDir)
		}
		if _, err := zw.CreateHeader(hdr); err != nil {
			return err
		}
		used[zipName] = struct{}{}
		return nil
	}

	addFile := func(local, zipName string, info os.FileInfo) error {
		f, err := os.Open(local)
		if err != nil {
			fails = append(fails, local)
			return nil
		}
		defer f.Close()

		zipName = uniqueZipName(zipName, used)
		hdr, err := zip.FileInfoHeader(info)
		if err != nil {
			fails = append(fails, local)
			return nil
		}
		hdr.Name = zipName
		hdr.Method = zip.Deflate
		w, err := zw.CreateHeader(hdr)
		if err != nil {
			return err
		}
		used[zipName] = struct{}{}

		for {
			n, rerr := f.Read(buf)
			if n > 0 {
				if _, werr := w.Write(buf[:n]); werr != nil {
					return werr
				}
			}
			if rerr != nil {
				if rerr != io.EOF {
					fails = append(fails, local)
				}
				break
			}
		}
		return nil
	}

	for _, top := range files {
		info, err := os.Stat(top)
		if err != nil {
			return err
		}
		base := filepath.Base(top)
		if base == `` || base == `.` || base == string(filepath.Separator) {
			return errors.New(`${i18n|COMMON.INVALID_PARAMETER}`)
		}

		if info.IsDir() {
			if err := addDir(base+`/`, info); err != nil {
				return err
			}
			err = filepath.Walk(top, func(p string, fi os.FileInfo, walkErr error) error {
				if walkErr != nil {
					fails = append(fails, p)
					if fi != nil && fi.IsDir() {
						return filepath.SkipDir
					}
					return nil
				}
				if p == top {
					return nil
				}
				rel, err := filepath.Rel(top, p)
				if err != nil {
					fails = append(fails, p)
					return nil
				}
				zipName := base + `/` + filepath.ToSlash(rel)

				if fi.IsDir() {
					return addDir(zipName+`/`, fi)
				}
				if fi.Mode()&os.ModeSymlink != 0 {
					target, err := os.Stat(p)
					if err != nil {
						fails = append(fails, p)
						return nil
					}
					if target.IsDir() {
						return nil // do not follow symlink loops
					}
					return addFile(p, zipName, target)
				}
				if !fi.Mode().IsRegular() {
					fails = append(fails, p)
					return nil
				}
				return addFile(p, zipName, fi)
			})
			if err != nil {
				return err
			}
		} else {
			if err := addFile(top, base, info); err != nil {
				return err
			}
		}
	}

	if comment := buildZipComment(fails); comment != `` {
		zw.SetComment(comment)
	}
	return zw.Close()
}

// UploadTextFile uploads a UTF-8 text file up to 2 MB.
func UploadTextFile(path, bridge string) error {
	f, err := os.Open(path)
	if err != nil {
		return err
	}
	defer f.Close()

	stat, err := f.Stat()
	if err != nil {
		return err
	}
	if stat.IsDir() {
		return errors.New(`${i18n|EXPLORER.FILE_OR_DIR_NOT_EXIST}`)
	}
	if stat.Size() > maxTextSize {
		return errors.New(`${i18n|EXPLORER.FILE_TOO_LARGE}`)
	}

	buf, err := io.ReadAll(io.LimitReader(f, maxTextSize+1))
	if err != nil {
		return err
	}
	if len(buf) > maxTextSize {
		return errors.New(`${i18n|EXPLORER.FILE_TOO_LARGE}`)
	}
	if !utf8.Valid(buf) {
		return errors.New(`${i18n|EXPLORER.UNSUPPORTED_ENCODING}`)
	}

	uploadReq := core.HTTP.R()
	uploadReq.SetHeaders(map[string]string{
		`FileName`: stat.Name(),
		`FileSize`: strconv.Itoa(len(buf)),
	})

	url := core.GetBaseURL(false) + `/api/bridge/push`
	resp, err := uploadReq.
		SetBody(buf).
		SetQueryParam(`bridge`, bridge).
		Send(`PUT`, url)
	if err != nil {
		return err
	}
	if !isSuccessStatus(resp.StatusCode) {
		return responseError(`upload text`, resp)
	}
	return nil
}