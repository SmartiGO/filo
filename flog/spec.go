package flog

import (
	"encoding/base64"
	"encoding/json"
	"fmt"
	"sort"
	"strconv"
	"strings"
	"time"

	"go.uber.org/zap/buffer"
	"go.uber.org/zap/zapcore"
)

const defaultEventName = "general"

var specBufferPool = buffer.NewPool()

type specEncoderConfig struct {
	isJSON      bool
	serviceName string
	environment string
}

type specEncoder struct {
	cfg    specEncoderConfig
	fields map[string]any
	prefix string
}

func newSpecEncoder(cfg specEncoderConfig) *specEncoder {
	return &specEncoder{cfg: cfg, fields: make(map[string]any)}
}

func (e *specEncoder) Clone() zapcore.Encoder {
	clone := &specEncoder{
		cfg:    e.cfg,
		fields: make(map[string]any, len(e.fields)),
		prefix: e.prefix,
	}
	for k, v := range e.fields {
		clone.fields[k] = v
	}
	return clone
}

func (e *specEncoder) put(key string, value any) {
	if e.prefix != "" {
		key = e.prefix + "." + key
	}
	e.fields[key] = value
}

func (e *specEncoder) AddArray(key string, marshaler zapcore.ArrayMarshaler) error {
	arr := &specArrayEncoder{}
	if err := marshaler.MarshalLogArray(arr); err != nil {
		return err
	}
	e.put(key, arr.elems)
	return nil
}

func (e *specEncoder) AddObject(key string, marshaler zapcore.ObjectMarshaler) error {
	m := zapcore.NewMapObjectEncoder()
	if err := marshaler.MarshalLogObject(m); err != nil {
		return err
	}
	e.put(key, m.Fields)
	return nil
}

func (e *specEncoder) AddBinary(key string, value []byte) {
	e.put(key, base64.StdEncoding.EncodeToString(value))
}

func (e *specEncoder) AddByteString(key string, value []byte) {
	e.put(key, string(value))
}

func (e *specEncoder) AddBool(key string, value bool) {
	e.put(key, value)
}

func (e *specEncoder) AddComplex128(key string, value complex128) {
	e.put(key, fmt.Sprint(value))
}

func (e *specEncoder) AddComplex64(key string, value complex64) {
	e.put(key, fmt.Sprint(value))
}

func (e *specEncoder) AddDuration(key string, value time.Duration) {
	e.put(key, value.String())
}

func (e *specEncoder) AddFloat64(key string, value float64) {
	e.put(key, value)
}

func (e *specEncoder) AddFloat32(key string, value float32) {
	e.put(key, float64(value))
}

func (e *specEncoder) AddInt(key string, value int) {
	e.put(key, int64(value))
}

func (e *specEncoder) AddInt64(key string, value int64) {
	e.put(key, value)
}

func (e *specEncoder) AddInt32(key string, value int32) {
	e.put(key, int64(value))
}

func (e *specEncoder) AddInt16(key string, value int16) {
	e.put(key, int64(value))
}

func (e *specEncoder) AddInt8(key string, value int8) {
	e.put(key, int64(value))
}

func (e *specEncoder) AddString(key, value string) {
	e.put(key, value)
}

func (e *specEncoder) AddTime(key string, value time.Time) {
	e.put(key, value.Format(time.RFC3339Nano))
}

func (e *specEncoder) AddUint(key string, value uint) {
	e.put(key, uint64(value))
}

func (e *specEncoder) AddUint64(key string, value uint64) {
	e.put(key, value)
}

func (e *specEncoder) AddUint32(key string, value uint32) {
	e.put(key, uint64(value))
}

func (e *specEncoder) AddUint16(key string, value uint16) {
	e.put(key, uint64(value))
}

func (e *specEncoder) AddUint8(key string, value uint8) {
	e.put(key, uint64(value))
}

func (e *specEncoder) AddUintptr(key string, value uintptr) {
	e.put(key, uint64(value))
}

func (e *specEncoder) AddReflected(key string, value interface{}) error {
	e.put(key, normalizeSpecValue(value))
	return nil
}

func (e *specEncoder) OpenNamespace(key string) {
	if e.prefix == "" {
		e.prefix = key
		return
	}
	e.prefix = e.prefix + "." + key
}

func (e *specEncoder) EncodeEntry(ent zapcore.Entry, fields []zapcore.Field) (*buffer.Buffer, error) {
	collector := &specEncoder{
		cfg:    e.cfg,
		fields: make(map[string]any, len(e.fields)+len(fields)),
		prefix: e.prefix,
	}
	for k, v := range e.fields {
		collector.fields[k] = v
	}
	for i := range fields {
		fields[i].AddTo(collector)
	}
	if e.cfg.isJSON {
		raw, err := json.Marshal(collector.jsonPayload(ent))
		if err != nil {
			return nil, err
		}
		buf := specBufferPool.Get()
		buf.AppendString(string(raw))
		buf.AppendByte('\n')
		return buf, nil
	}
	line := collector.consoleLine(ent)
	buf := specBufferPool.Get()
	buf.AppendString(line)
	buf.AppendByte('\n')
	return buf, nil
}

// splitFields 将保留字段提升到顶层，其余字段放入 attributes。
//
// 保留字段一旦由调用方显式提供（即使值为空字符串）就原样保留在顶层，满足规范
// 「链路标识存在时使用实际值，不存在时完全不出现该键」；service_name / environment /
// event_name 为空值时在渲染阶段回退到配置或默认值。
func (e *specEncoder) splitFields() (map[string]any, map[string]any) {
	top := make(map[string]any)
	attrs := make(map[string]any)
	for k, v := range e.fields {
		switch k {
		case "service_name", "environment", "event_name",
			"error_code", "error_kind", "error_message",
			"trace_id", "request_id", "span_id":
			top[k] = v
		default:
			attrs[k] = v
		}
	}
	return top, attrs
}

func (e *specEncoder) resolvedServiceName(top map[string]any) string {
	if v, ok := top["service_name"]; ok {
		if s, ok := v.(string); ok && strings.TrimSpace(s) != "" {
			return s
		}
	}
	return e.cfg.serviceName
}

func (e *specEncoder) resolvedEventName(top map[string]any) string {
	if v, ok := top["event_name"]; ok {
		if s, ok := v.(string); ok && strings.TrimSpace(s) != "" {
			return s
		}
	}
	return defaultEventName
}

func (e *specEncoder) resolvedEnvironment(top map[string]any) string {
	if v, ok := top["environment"]; ok {
		if s, ok := v.(string); ok && strings.TrimSpace(s) != "" {
			return s
		}
	}
	if env := strings.TrimSpace(e.cfg.environment); env != "" {
		return env
	}
	return "unknown"
}

func (e *specEncoder) jsonPayload(ent zapcore.Entry) map[string]any {
	top, attrs := e.splitFields()
	payload := map[string]any{
		"timestamp":    ent.Time.UTC().Format("2006-01-02T15:04:05.000Z07:00"),
		"level":        strings.ToLower(ent.Level.String()),
		"service_name": e.resolvedServiceName(top),
		"environment":  e.resolvedEnvironment(top),
		"event_name":   e.resolvedEventName(top),
		"message":      ent.Message,
		"attributes":   attrs,
	}
	for _, key := range []string{"error_code", "error_kind", "error_message", "trace_id", "request_id", "span_id"} {
		if v, ok := top[key]; ok {
			payload[key] = v
		}
	}
	return payload
}

func (e *specEncoder) consoleLine(ent zapcore.Entry) string {
	top, attrs := e.splitFields()
	var b strings.Builder
	if !ent.Time.IsZero() {
		b.WriteString(ent.Time.Format("2006-01-02 15:04:05.000"))
		b.WriteByte(' ')
	}
	b.WriteString(strings.ToUpper(ent.Level.String()))
	b.WriteByte(' ')
	if ent.Caller.Defined {
		b.WriteByte('[')
		b.WriteString(ent.Caller.TrimmedPath())
		b.WriteString("] ")
	}
	b.WriteString(ent.Message)

	writeKV := func(key string, value any) {
		b.WriteByte(' ')
		b.WriteString(key)
		b.WriteByte('=')
		b.WriteString(formatSpecValue(value))
	}
	writeKV("service_name", e.resolvedServiceName(top))
	writeKV("environment", e.resolvedEnvironment(top))
	writeKV("event_name", e.resolvedEventName(top))
	for _, key := range []string{"error_code", "error_kind", "error_message", "trace_id", "request_id", "span_id"} {
		if v, ok := top[key]; ok {
			writeKV(key, v)
		}
	}
	keys := make([]string, 0, len(attrs))
	for k := range attrs {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	for _, k := range keys {
		writeKV(k, attrs[k])
	}
	return b.String()
}

func normalizeSpecValue(value any) any {
	switch v := value.(type) {
	case nil:
		return nil
	case error:
		return v.Error()
	case time.Time:
		return v.Format(time.RFC3339Nano)
	default:
		return v
	}
}

func formatSpecValue(value any) string {
	switch v := value.(type) {
	case nil:
		return `""`
	case string:
		if v == "" {
			return `""`
		}
		if strings.ContainsAny(v, " \t\r\n=\"") {
			return strconv.Quote(v)
		}
		return v
	case error:
		return formatSpecValue(v.Error())
	case time.Time:
		return v.Format(time.RFC3339Nano)
	default:
		return fmt.Sprint(v)
	}
}

type specArrayEncoder struct {
	elems []any
}

func (a *specArrayEncoder) AppendBool(value bool) { a.elems = append(a.elems, value) }

func (a *specArrayEncoder) AppendByteString(value []byte) {
	a.elems = append(a.elems, string(value))
}

func (a *specArrayEncoder) AppendComplex128(value complex128) {
	a.elems = append(a.elems, fmt.Sprint(value))
}

func (a *specArrayEncoder) AppendComplex64(value complex64) {
	a.elems = append(a.elems, fmt.Sprint(value))
}

func (a *specArrayEncoder) AppendFloat64(value float64) { a.elems = append(a.elems, value) }

func (a *specArrayEncoder) AppendFloat32(value float32) {
	a.elems = append(a.elems, float64(value))
}

func (a *specArrayEncoder) AppendInt(value int) { a.elems = append(a.elems, int64(value)) }

func (a *specArrayEncoder) AppendInt64(value int64) { a.elems = append(a.elems, value) }

func (a *specArrayEncoder) AppendInt32(value int32) { a.elems = append(a.elems, int64(value)) }

func (a *specArrayEncoder) AppendInt16(value int16) { a.elems = append(a.elems, int64(value)) }

func (a *specArrayEncoder) AppendInt8(value int8) { a.elems = append(a.elems, int64(value)) }

func (a *specArrayEncoder) AppendString(value string) { a.elems = append(a.elems, value) }

func (a *specArrayEncoder) AppendUint(value uint) { a.elems = append(a.elems, uint64(value)) }

func (a *specArrayEncoder) AppendUint64(value uint64) { a.elems = append(a.elems, value) }

func (a *specArrayEncoder) AppendUint32(value uint32) { a.elems = append(a.elems, uint64(value)) }

func (a *specArrayEncoder) AppendUint16(value uint16) { a.elems = append(a.elems, uint64(value)) }

func (a *specArrayEncoder) AppendUint8(value uint8) { a.elems = append(a.elems, uint64(value)) }

func (a *specArrayEncoder) AppendUintptr(value uintptr) { a.elems = append(a.elems, uint64(value)) }

func (a *specArrayEncoder) AppendDuration(value time.Duration) {
	a.elems = append(a.elems, value.String())
}

func (a *specArrayEncoder) AppendTime(value time.Time) {
	a.elems = append(a.elems, value.Format(time.RFC3339Nano))
}

func (a *specArrayEncoder) AppendArray(marshaler zapcore.ArrayMarshaler) error {
	child := &specArrayEncoder{}
	if err := marshaler.MarshalLogArray(child); err != nil {
		return err
	}
	a.elems = append(a.elems, child.elems)
	return nil
}

func (a *specArrayEncoder) AppendObject(marshaler zapcore.ObjectMarshaler) error {
	m := zapcore.NewMapObjectEncoder()
	if err := marshaler.MarshalLogObject(m); err != nil {
		return err
	}
	a.elems = append(a.elems, m.Fields)
	return nil
}

func (a *specArrayEncoder) AppendReflected(value interface{}) error {
	a.elems = append(a.elems, normalizeSpecValue(value))
	return nil
}
