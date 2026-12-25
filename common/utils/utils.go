package utils

import (
	"bytes"
	"crypto/aes"
	"crypto/cipher"
	"crypto/md5"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"reflect"
	"time"
	"unsafe"

	jsoniter "github.com/json-iterator/go"
)

var (
	ErrEntityInvalid      = errors.New(`common.ENTITY_INVALID`)
	ErrFailedVerification = errors.New(`common.ENTITY_CHECK_FAILED`)
	JSON                  = jsoniter.ConfigCompatibleWithStandardLibrary
)

// ============================================================================
// time.go (merged)
// ============================================================================

var Now time.Time = time.Now()
var Unix int64 = Now.Unix()

// To prevent call time.Now().Unix() too often.
func init() {
	go func() {
		for now := range time.NewTicker(time.Second).C {
			Now = now
			Unix = now.Unix()
		}
	}()
}

// ============================================================================
// utils.go
// ============================================================================

func If[T any](b bool, t, f T) T {
	if b {
		return t
	}
	return f
}

func Min[T int | int32 | int64 | uint | uint32 | uint64 | float32 | float64](a, b T) T {
	if a < b {
		return a
	}
	return b
}

func Max[T int | int32 | int64 | uint | uint32 | uint64 | float32 | float64](a, b T) T {
	if a > b {
		return a
	}
	return b
}

func XOR(data []byte, key []byte) []byte {
	if len(key) == 0 {
		return data
	}
	for i := 0; i < len(data); i++ {
		data[i] = data[i] ^ key[i%len(key)]
	}
	return data
}

func GenRandByte(n int) []byte {
	if n <= 0 {
		return nil
	}
	secBuffer := make([]byte, n)
	_, _ = rand.Reader.Read(secBuffer)
	return secBuffer
}

func GetStrUUID() string {
	return hex.EncodeToString(GenRandByte(16))
}

func GetUUID() []byte {
	return GenRandByte(16)
}

func GetMD5(data []byte) ([]byte, string) {
	hash := md5.New()
	hash.Write(data)
	result := hash.Sum(nil)
	hash.Reset()
	return result, hex.EncodeToString(result)
}

func Encrypt(data []byte, key []byte) ([]byte, error) {
	nonce := make([]byte, 64)
	_, _ = rand.Reader.Read(nonce)
	data = append(data, nonce...)

	hash, _ := GetMD5(data)
	block, err := aes.NewCipher(key)
	if err != nil {
		return nil, err
	}
	stream := cipher.NewCTR(block, hash)
	encBuffer := make([]byte, len(data))
	stream.XORKeyStream(encBuffer, data)
	return append(hash, encBuffer...), nil
}

func Decrypt(data []byte, key []byte) ([]byte, error) {
	// MD5[16 bytes] + Data[n bytes] + Nonce[64 bytes]
	dataLen := len(data)
	if dataLen <= 16+64 {
		return nil, ErrEntityInvalid
	}
	block, err := aes.NewCipher(key)
	if err != nil {
		return nil, err
	}
	stream := cipher.NewCTR(block, data[:16])
	decBuffer := make([]byte, dataLen-16)
	stream.XORKeyStream(decBuffer, data[16:])

	hash, _ := GetMD5(decBuffer)
	if !bytes.Equal(hash, data[:16]) {
		return nil, ErrFailedVerification
	}
	return decBuffer[:dataLen-16-64], nil
}

func FormatSize(size int64) string {
	sizes := []string{`B`, `KB`, `MB`, `GB`, `TB`, `PB`, `EB`, `ZB`, `YB`}
	i := 0
	for size >= 1024 && i < len(sizes)-1 {
		size /= 1024
		i++
	}
	return fmt.Sprintf(`%d%s`, size, sizes[i])
}

func clampRange(n int, r ...int) (int, int) {
	start, end := 0, n
	if len(r) >= 1 {
		start = r[0]
		if start < 0 {
			start = 0
		}
		if start > n {
			start = n
		}
	}
	if len(r) >= 2 {
		end = r[1]
		if end < start {
			end = start
		}
		if end > n {
			end = n
		}
	}
	return start, end
}

func BytesToString(b []byte, r ...int) string {
	start, end := clampRange(len(b), r...)
	if end <= start {
		return ``
	}
	ptr := unsafe.Pointer(&b[0])
	if start > 0 {
		ptr = unsafe.Add(ptr, uintptr(start))
	}
	sh := reflect.StringHeader{Data: uintptr(ptr), Len: end - start}
	return *(*string)(unsafe.Pointer(&sh))
}

func StringToBytes(s string, r ...int) []byte {
	start, end := clampRange(len(s), r...)
	if end <= start {
		return []byte{}
	}
	sh := (*reflect.StringHeader)(unsafe.Pointer(&s))
	ptr := unsafe.Pointer(sh.Data)
	if start > 0 {
		ptr = unsafe.Add(ptr, uintptr(start))
	}
	sliceHeader := reflect.SliceHeader{
		Data: uintptr(ptr),
		Len:  end - start,
		Cap:  end - start,
	}
	return *(*[]byte)(unsafe.Pointer(&sliceHeader))
}

func subSlice[T any](data *[]T, start, length int) *[]T {
	if data == nil {
		empty := make([]T, 0)
		return &empty
	}
	src := *data
	if start < 0 {
		start = 0
	}
	if start > len(src) {
		start = len(src)
	}
	if length < 0 {
		length = 0
	}
	if start+length > len(src) {
		length = len(src) - start
	}
	if length == 0 {
		empty := make([]T, 0)
		return &empty
	}
	var zero T
	base := unsafe.Pointer(&src[0])
	ptr := unsafe.Add(base, uintptr(start)*unsafe.Sizeof(zero))
	out := unsafe.Slice((*T)(ptr), length)
	return &out
}

func GetSlicePrefix[T any](data *[]T, n int) *[]T {
	return subSlice(data, 0, n)
}

func GetSliceSuffix[T any](data *[]T, n int) *[]T {
	if data == nil {
		empty := make([]T, 0)
		return &empty
	}
	ln := len(*data)
	if n < 0 {
		n = 0
	}
	if n > ln {
		n = ln
	}
	return subSlice(data, ln-n, n)
}

func GetSliceChunk[T any](data *[]T, start, end int) *[]T {
	if data == nil {
		empty := make([]T, 0)
		return &empty
	}
	ln := len(*data)
	if start < 0 {
		start = 0
	}
	if start > ln {
		start = ln
	}
	if end < start {
		end = start
	}
	if end > ln {
		end = ln
	}
	return subSlice(data, start, end-start)
}

func CheckBinaryPack(data []byte) (byte, byte, bool) {
	if len(data) >= 8 {
		if bytes.Equal(data[:4], []byte{34, 22, 19, 17}) {
			if data[4] == 20 || data[4] == 21 {
				return data[4], data[5], true
			}
		}
	}
	return 0, 0, false
}