package modules

import (
	"encoding/json"
	"math"
	"reflect"
	"strconv"
)

type Packet struct {
	Code  int            `json:"code"`
	Act   string         `json:"act,omitempty"`
	Msg   string         `json:"msg,omitempty"`
	Data  map[string]any `json:"data,omitempty"`
	Event string         `json:"event,omitempty"`
}

type CommonPack struct {
	Code  int    `json:"code"`
	Act   string `json:"act,omitempty"`
	Msg   string `json:"msg,omitempty"`
	Data  any    `json:"data,omitempty"`
	Event string `json:"event,omitempty"`
}

type Device struct {
	ID       string `json:"id"`
	OS       string `json:"os"`
	Arch     string `json:"arch"`
	LAN      string `json:"lan"`
	WAN      string `json:"wan"`
	MAC      string `json:"mac"`
	Net      Net    `json:"net"`
	CPU      CPU    `json:"cpu"`
	RAM      IO     `json:"ram"`
	Disk     IO     `json:"disk"`
	Uptime   uint64 `json:"uptime"`
	Latency  uint   `json:"latency"`
	Hostname string `json:"hostname"`
	Username string `json:"username"`
}

type IO struct {
	Total uint64  `json:"total"`
	Used  uint64  `json:"used"`
	Usage float64 `json:"usage"`
}

type CPU struct {
	Model string  `json:"model"`
	Usage float64 `json:"usage"`
	Cores struct {
		Logical  int `json:"logical"`
		Physical int `json:"physical"`
	} `json:"cores"`
}

type Net struct {
	Sent uint64 `json:"sent"`
	Recv uint64 `json:"recv"`
}

// ---------------------------------------------------------------------------
// Platform-independent integer limits
// ---------------------------------------------------------------------------

const (
	minInt32  = -1 << 31
	maxInt32  = 1<<31 - 1
	maxUint32 = 1<<32 - 1
)

const (
	maxInt  = int(^uint(0) >> 1)
	minInt  = -maxInt - 1
	maxUint = ^uint(0)
)

// Float boundaries for safe conversions. Note that 2^63 and 2^64 are exactly
// representable in float64, while (2^63 - 1) and (2^64 - 1) are not; the upper
// bound is therefore exclusive.
const (
	int64MinAsFloat = -9223372036854775808.0 // -2^63
	int64MaxAsFloat = 9223372036854775808.0  //  2^63 (exclusive)
	uint64MaxAsFloat = 18446744073709551616.0 // 2^64 (exclusive)
)

// ---------------------------------------------------------------------------
// Packet constructors / accessors
// ---------------------------------------------------------------------------

// NewPacket creates a Packet with an initialized Data map.
func NewPacket(act string, code int) *Packet {
	return &Packet{
		Act:  act,
		Code: code,
		Data: map[string]any{},
	}
}

// SetData stores a value in the packet payload, initializing Data if needed.
func (p *Packet) SetData(key string, value any) {
	if p.Data == nil {
		p.Data = map[string]any{}
	}
	p.Data[key] = value
}

// Has reports whether the payload contains the given key.
func (p *Packet) Has(key string) bool {
	if p == nil || p.Data == nil {
		return false
	}
	_, ok := p.Data[key]
	return ok
}

// Get returns the raw payload value for key.
func (p *Packet) Get(key string) (any, bool) {
	if p == nil || p.Data == nil {
		return nil, false
	}
	v, ok := p.Data[key]
	return v, ok
}

// GetData returns the payload value for key converted to the requested kind.
// It accepts exact Go types as well as JSON-decoded numbers (float64 and
// json.Number), with lossless range checks when narrowing.
func (p *Packet) GetData(key string, t reflect.Kind) (any, bool) {
	if p == nil || p.Data == nil {
		return nil, false
	}
	data, ok := p.Data[key]
	if !ok || data == nil {
		return nil, false
	}

	switch t {
	case reflect.String:
		v, ok := data.(string)
		if !ok {
			return nil, false
		}
		return v, true

	case reflect.Bool:
		v, ok := data.(bool)
		if !ok {
			return nil, false
		}
		return v, true

	case reflect.Float64:
		v, ok := toFloat64(data)
		if !ok {
			return nil, false
		}
		return v, true

	case reflect.Int:
		v, ok := toInt64(data)
		if !ok || v < int64(minInt) || v > int64(maxInt) {
			return nil, false
		}
		return int(v), true

	case reflect.Int32:
		v, ok := toInt64(data)
		if !ok || v < minInt32 || v > maxInt32 {
			return nil, false
		}
		return int32(v), true

	case reflect.Int64:
		v, ok := toInt64(data)
		if !ok {
			return nil, false
		}
		return v, true

	case reflect.Uint:
		v, ok := toUint64(data)
		if !ok || v > uint64(maxUint) {
			return nil, false
		}
		return uint(v), true

	case reflect.Uint32:
		v, ok := toUint64(data)
		if !ok || v > maxUint32 {
			return nil, false
		}
		return uint32(v), true

	case reflect.Uint64:
		v, ok := toUint64(data)
		if !ok {
			return nil, false
		}
		return v, true

	default:
		return nil, false
	}
}

// ---------------------------------------------------------------------------
// Convenience typed getters
// ---------------------------------------------------------------------------

func (p *Packet) GetString(key string) (string, bool) {
	v, ok := p.GetData(key, reflect.String)
	if !ok {
		return ``, false
	}
	return v.(string), true
}

func (p *Packet) GetBool(key string) (bool, bool) {
	v, ok := p.GetData(key, reflect.Bool)
	if !ok {
		return false, false
	}
	return v.(bool), true
}

func (p *Packet) GetInt(key string) (int, bool) {
	v, ok := p.GetData(key, reflect.Int)
	if !ok {
		return 0, false
	}
	return v.(int), true
}

func (p *Packet) GetInt32(key string) (int32, bool) {
	v, ok := p.GetData(key, reflect.Int32)
	if !ok {
		return 0, false
	}
	return v.(int32), true
}

func (p *Packet) GetInt64(key string) (int64, bool) {
	v, ok := p.GetData(key, reflect.Int64)
	if !ok {
		return 0, false
	}
	return v.(int64), true
}

func (p *Packet) GetUint(key string) (uint, bool) {
	v, ok := p.GetData(key, reflect.Uint)
	if !ok {
		return 0, false
	}
	return v.(uint), true
}

func (p *Packet) GetUint32(key string) (uint32, bool) {
	v, ok := p.GetData(key, reflect.Uint32)
	if !ok {
		return 0, false
	}
	return v.(uint32), true
}

func (p *Packet) GetUint64(key string) (uint64, bool) {
	v, ok := p.GetData(key, reflect.Uint64)
	if !ok {
		return 0, false
	}
	return v.(uint64), true
}

func (p *Packet) GetFloat64(key string) (float64, bool) {
	v, ok := p.GetData(key, reflect.Float64)
	if !ok {
		return 0, false
	}
	return v.(float64), true
}

// GetStrings returns a string slice from either []string or a JSON-decoded
// []any. Non-string elements in []any are skipped (matching the existing
// handler behavior when parsing the `files` payload).
func (p *Packet) GetStrings(key string) ([]string, bool) {
	if p == nil || p.Data == nil {
		return nil, false
	}
	raw, ok := p.Data[key]
	if !ok || raw == nil {
		return nil, false
	}
	switch v := raw.(type) {
	case []string:
		out := make([]string, len(v))
		copy(out, v)
		return out, true
	case []any:
		out := make([]string, 0, len(v))
		for _, item := range v {
			if s, ok := item.(string); ok {
				out = append(out, s)
			}
		}
		return out, true
	default:
		return nil, false
	}
}

// GetMap returns a nested map[string]any.
func (p *Packet) GetMap(key string) (map[string]any, bool) {
	if p == nil || p.Data == nil {
		return nil, false
	}
	raw, ok := p.Data[key]
	if !ok || raw == nil {
		return nil, false
	}
	m, ok := raw.(map[string]any)
	return m, ok
}

// ---------------------------------------------------------------------------
// Numeric conversion helpers
// ---------------------------------------------------------------------------

func toFloat64(v any) (float64, bool) {
	switch n := v.(type) {
	case float64:
		return n, true
	case float32:
		return float64(n), true
	case int:
		return float64(n), true
	case int8:
		return float64(n), true
	case int16:
		return float64(n), true
	case int32:
		return float64(n), true
	case int64:
		return float64(n), true
	case uint:
		return float64(n), true
	case uint8:
		return float64(n), true
	case uint16:
		return float64(n), true
	case uint32:
		return float64(n), true
	case uint64:
		return float64(n), true
	case json.Number:
		f, err := n.Float64()
		if err != nil {
			return 0, false
		}
		return f, true
	}
	return 0, false
}

func toInt64(v any) (int64, bool) {
	switch n := v.(type) {
	case int64:
		return n, true
	case int:
		return int64(n), true
	case int32:
		return int64(n), true
	case int16:
		return int64(n), true
	case int8:
		return int64(n), true
	case uint64:
		if n > math.MaxInt64 {
			return 0, false
		}
		return int64(n), true
	case uint32:
		return int64(n), true
	case uint16:
		return int64(n), true
	case uint8:
		return int64(n), true
	case uint:
		if uint64(n) > math.MaxInt64 {
			return 0, false
		}
		return int64(n), true
	case float64:
		return floatToInt64(n)
	case float32:
		return floatToInt64(float64(n))
	case json.Number:
		if i, err := n.Int64(); err == nil {
			return i, true
		}
		f, err := n.Float64()
		if err != nil {
			return 0, false
		}
		return floatToInt64(f)
	}
	return 0, false
}

func floatToInt64(f float64) (int64, bool) {
	if math.IsNaN(f) || math.IsInf(f, 0) {
		return 0, false
	}
	if f != math.Trunc(f) {
		return 0, false
	}
	if f < int64MinAsFloat || f >= int64MaxAsFloat {
		return 0, false
	}
	return int64(f), true
}

func toUint64(v any) (uint64, bool) {
	switch n := v.(type) {
	case uint64:
		return n, true
	case uint:
		return uint64(n), true
	case uint32:
		return uint64(n), true
	case uint16:
		return uint64(n), true
	case uint8:
		return uint64(n), true
	case int64:
		if n < 0 {
			return 0, false
		}
		return uint64(n), true
	case int:
		if n < 0 {
			return 0, false
		}
		return uint64(n), true
	case int32:
		if n < 0 {
			return 0, false
		}
		return uint64(n), true
	case int16:
		if n < 0 {
			return 0, false
		}
		return uint64(n), true
	case int8:
		if n < 0 {
			return 0, false
		}
		return uint64(n), true
	case float64:
		return floatToUint64(n)
	case float32:
		return floatToUint64(float64(n))
	case json.Number:
		if u, err := strconv.ParseUint(string(n), 10, 64); err == nil {
			return u, true
		}
		f, err := n.Float64()
		if err != nil {
			return 0, false
		}
		return floatToUint64(f)
	}
	return 0, false
}

func floatToUint64(f float64) (uint64, bool) {
	if math.IsNaN(f) || math.IsInf(f, 0) {
		return 0, false
	}
	if f != math.Trunc(f) {
		return 0, false
	}
	if f < 0 || f >= uint64MaxAsFloat {
		return 0, false
	}
	return uint64(f), true
}