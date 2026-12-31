package flog

import (
	"encoding/base64"
	"encoding/json"
	"fmt"
	"math"
	"sort"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"go.uber.org/zap/buffer"
	"go.uber.org/zap/zapcore"
)

const defaultEventName = "general"

var specBufferPool = buffer.NewPool()

type specEncoderConfig struct {
	isJSON           bool
	serviceName      string
	environment      string
	fieldTransform   FieldTransformer
	durationAsMillis bool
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
	arr := &specArrayEncoder{durationAsMillis: e.cfg.durationAsMillis}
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
	if e.cfg.durationAsMillis {
		e.put(key, value.Milliseconds())
		return
	}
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
	values := e.fields
	_, hasStackField := values["stacktrace"]
	needCollect := len(fields) > 0 || e.cfg.fieldTransform != nil || (!hasStackField && strings.TrimSpace(ent.Stack) != "")
	if needCollect {
		merged := make(map[string]any, len(e.fields)+len(fields)+1)
		for k, v := range e.fields {
			merged[k] = v
		}
		collector := &specEncoder{cfg: e.cfg, fields: merged, prefix: e.prefix}
		for i := range fields {
			fields[i].AddTo(collector)
		}
		if _, ok := collector.fields["stacktrace"]; !ok && strings.TrimSpace(ent.Stack) != "" {
			collector.fields["stacktrace"] = ent.Stack
		}
		if e.cfg.fieldTransform != nil {
			for key, value := range collector.fields {
				transformed, keep := collector.cfg.fieldTransform(key, value)
				if isProtectedField(key) {
					if !keep || transformed == nil {
						continue
					}
					collector.fields[key] = transformed
					continue
				}
				if !keep {
					delete(collector.fields, key)
					continue
				}
				collector.fields[key] = transformed
			}
		}
		values = collector.fields
	}
	buf := specBufferPool.Get()
	if e.cfg.isJSON {
		if err := writeJSONPayload(buf, e.cfg, ent, values); err != nil {
			buf.Free()
			return nil, err
		}
	} else {
		buf.AppendString(consoleLine(e.cfg, ent, values))
	}
	buf.AppendByte('\n')
	return buf, nil
}

func isProtectedField(key string) bool {
	switch key {
	case "service_name", "environment", "event_name",
		"error_code", "error_kind", "error_message",
		"trace_id", "request_id", "span_id", "sampled":
		return true
	default:
		return false
	}
}

func isIDField(key string) bool {
	switch key {
	case "trace_id", "request_id", "span_id":
		return true
	default:
		return false
	}
}

func isEmptyIDField(key string, value any) bool {
	if !isIDField(key) {
		return false
	}
	if value == nil {
		return true
	}
	s, ok := value.(string)
	return ok && strings.TrimSpace(s) == ""
}

func isReservedField(key string) bool {
	switch key {
	case "service_name", "environment", "event_name",
		"error_code", "error_kind", "error_message",
		"trace_id", "request_id", "span_id", "sampled", "stacktrace":
		return true
	default:
		return false
	}
}

func resolvedServiceName(cfg specEncoderConfig, fields map[string]any) string {
	if v, ok := fields["service_name"]; ok {
		if s, ok := v.(string); ok && strings.TrimSpace(s) != "" {
			return s
		}
	}
	return cfg.serviceName
}

func resolvedEventName(fields map[string]any) string {
	if v, ok := fields["event_name"]; ok {
		if s, ok := v.(string); ok && strings.TrimSpace(s) != "" {
			return s
		}
	}
	return defaultEventName
}

func resolvedEnvironment(cfg specEncoderConfig, fields map[string]any) string {
	if v, ok := fields["environment"]; ok {
		if s, ok := v.(string); ok && strings.TrimSpace(s) != "" {
			return s
		}
	}
	if env := strings.TrimSpace(cfg.environment); env != "" {
		return env
	}
	return "unknown"
}

func writeJSONPayload(buf *buffer.Buffer, cfg specEncoderConfig, ent zapcore.Entry, fields map[string]any) error {
	buf.AppendByte('{')
	first := true
	writeKey := func(key string) {
		if !first {
			buf.AppendByte(',')
		}
		first = false
		appendJSONString(buf, key)
		buf.AppendByte(':')
	}
	writeKey("attributes")
	if err := writeJSONAttributes(buf, fields); err != nil {
		return err
	}
	writeKey("environment")
	appendJSONString(buf, resolvedEnvironment(cfg, fields))
	for _, key := range []string{"error_code", "error_kind", "error_message"} {
		if v, ok := fields[key]; ok {
			writeKey(key)
			if err := appendJSONValue(buf, v); err != nil {
				return err
			}
		}
	}
	writeKey("event_name")
	appendJSONString(buf, resolvedEventName(fields))
	writeKey("level")
	appendJSONString(buf, strings.ToLower(ent.Level.String()))
	writeKey("message")
	appendJSONString(buf, ent.Message)
	if v, ok := fields["request_id"]; ok && !isEmptyIDField("request_id", v) {
		writeKey("request_id")
		if err := appendJSONValue(buf, v); err != nil {
			return err
		}
	}
	if v, ok := fields["sampled"]; ok {
		writeKey("sampled")
		if err := appendJSONValue(buf, v); err != nil {
			return err
		}
	}
	writeKey("service_name")
	appendJSONString(buf, resolvedServiceName(cfg, fields))
	if v, ok := fields["span_id"]; ok && !isEmptyIDField("span_id", v) {
		writeKey("span_id")
		if err := appendJSONValue(buf, v); err != nil {
			return err
		}
	}
	if v, ok := fields["stacktrace"]; ok {
		writeKey("stacktrace")
		if err := appendJSONValue(buf, v); err != nil {
			return err
		}
	}
	writeKey("timestamp")
	appendJSONString(buf, ent.Time.UTC().Format("2006-01-02T15:04:05.000Z07:00"))
	if v, ok := fields["trace_id"]; ok && !isEmptyIDField("trace_id", v) {
		writeKey("trace_id")
		if err := appendJSONValue(buf, v); err != nil {
			return err
		}
	}
	buf.AppendByte('}')
	return nil
}

func writeJSONAttributes(buf *buffer.Buffer, fields map[string]any) error {
	buf.AppendByte('{')
	keys := make([]string, 0, len(fields))
	for k := range fields {
		if !isReservedField(k) {
			keys = append(keys, k)
		}
	}
	sort.Strings(keys)
	for i, k := range keys {
		if i > 0 {
			buf.AppendByte(',')
		}
		appendJSONString(buf, k)
		buf.AppendByte(':')
		if err := appendJSONValue(buf, fields[k]); err != nil {
			return err
		}
	}
	buf.AppendByte('}')
	return nil
}

func appendJSONValue(buf *buffer.Buffer, value any) error {
	switch v := value.(type) {
	case nil:
		buf.AppendString("null")
	case string:
		appendJSONString(buf, v)
	case bool:
		buf.AppendBool(v)
	case int:
		buf.AppendInt(int64(v))
	case int8:
		buf.AppendInt(int64(v))
	case int16:
		buf.AppendInt(int64(v))
	case int32:
		buf.AppendInt(int64(v))
	case int64:
		buf.AppendInt(v)
	case uint:
		buf.AppendUint(uint64(v))
	case uint8:
		buf.AppendUint(uint64(v))
	case uint16:
		buf.AppendUint(uint64(v))
	case uint32:
		buf.AppendUint(uint64(v))
	case uint64:
		buf.AppendUint(v)
	case float32:
		f := float64(v)
		if math.IsNaN(f) || math.IsInf(f, 0) {
			buf.AppendString("null")
			break
		}
		buf.AppendFloat(f, 32)
	case float64:
		if math.IsNaN(v) || math.IsInf(v, 0) {
			buf.AppendString("null")
			break
		}
		buf.AppendFloat(v, 64)
	case []any:
		if v == nil {
			buf.AppendString("null")
			break
		}
		buf.AppendByte('[')
		for i, item := range v {
			if i > 0 {
				buf.AppendByte(',')
			}
			if err := appendJSONValue(buf, item); err != nil {
				return err
			}
		}
		buf.AppendByte(']')
	case map[string]any:
		if v == nil {
			buf.AppendString("null")
			break
		}
		buf.AppendByte('{')
		keys := make([]string, 0, len(v))
		for k := range v {
			keys = append(keys, k)
		}
		sort.Strings(keys)
		for i, k := range keys {
			if i > 0 {
				buf.AppendByte(',')
			}
			appendJSONString(buf, k)
			buf.AppendByte(':')
			if err := appendJSONValue(buf, v[k]); err != nil {
				return err
			}
		}
		buf.AppendByte('}')
	default:
		raw, err := json.Marshal(v)
		if err != nil {
			return err
		}
		buf.AppendBytes(raw)
	}
	return nil
}

func appendJSONString(buf *buffer.Buffer, s string) {
	const hex = "0123456789abcdef"
	buf.AppendByte('"')
	for i := 0; i < len(s); {
		r, size := utf8.DecodeRuneInString(s[i:])
		if r == utf8.RuneError && size == 1 {
			buf.AppendString(`\ufffd`)
			i++
			continue
		}
		if r < 0x80 {
			switch r {
			case '\\':
				buf.AppendString(`\\`)
			case '"':
				buf.AppendString(`\"`)
			case '\n':
				buf.AppendString(`\n`)
			case '\r':
				buf.AppendString(`\r`)
			case '\t':
				buf.AppendString(`\t`)
			case '\b':
				buf.AppendString(`\b`)
			case '\f':
				buf.AppendString(`\f`)
			case '<':
				buf.AppendString(`\u003c`)
			case '>':
				buf.AppendString(`\u003e`)
			case '&':
				buf.AppendString(`\u0026`)
			default:
				if r < 0x20 {
					buf.AppendString(`\u00`)
					buf.AppendByte(hex[byte(r)>>4])
					buf.AppendByte(hex[byte(r)&0x0f])
				} else {
					buf.AppendByte(byte(r))
				}
			}
			i += size
			continue
		}
		switch r {
		case '\u2028':
			buf.AppendString(`\u2028`)
		case '\u2029':
			buf.AppendString(`\u2029`)
		default:
			buf.AppendString(s[i : i+size])
		}
		i += size
	}
	buf.AppendByte('"')
}

func consoleLine(cfg specEncoderConfig, ent zapcore.Entry, fields map[string]any) string {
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
	writeKV("service_name", resolvedServiceName(cfg, fields))
	writeKV("environment", resolvedEnvironment(cfg, fields))
	writeKV("event_name", resolvedEventName(fields))
	for _, key := range []string{"error_code", "error_kind", "error_message", "trace_id", "request_id", "span_id", "sampled", "stacktrace"} {
		if v, ok := fields[key]; ok && !isEmptyIDField(key, v) {
			writeKV(key, v)
		}
	}
	keys := make([]string, 0, len(fields))
	for k := range fields {
		if !isReservedField(k) {
			keys = append(keys, k)
		}
	}
	sort.Strings(keys)
	for _, k := range keys {
		writeKV(k, fields[k])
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
	elems            []any
	durationAsMillis bool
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
	if a.durationAsMillis {
		a.elems = append(a.elems, value.Milliseconds())
		return
	}
	a.elems = append(a.elems, value.String())
}

func (a *specArrayEncoder) AppendTime(value time.Time) {
	a.elems = append(a.elems, value.Format(time.RFC3339Nano))
}

func (a *specArrayEncoder) AppendArray(marshaler zapcore.ArrayMarshaler) error {
	child := &specArrayEncoder{durationAsMillis: a.durationAsMillis}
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
