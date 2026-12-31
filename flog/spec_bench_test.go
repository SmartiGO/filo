package flog

import (
	"testing"
	"time"

	"go.uber.org/zap/zapcore"
)

func BenchmarkSpecEncoderJSON(b *testing.B) {
	benchmarkSpecEncoder(b, true, false)
}

func BenchmarkSpecEncoderJSONCallFields(b *testing.B) {
	benchmarkSpecEncoder(b, true, true)
}

func BenchmarkSpecEncoderConsole(b *testing.B) {
	benchmarkSpecEncoder(b, false, false)
}

func benchmarkSpecEncoder(b *testing.B, isJSON, callFields bool) {
	enc := newSpecEncoder(specEncoderConfig{isJSON: isJSON, serviceName: "svc", environment: "production"})
	enc.fields["component"] = "storage"
	enc.fields["provider_id"] = uint32(7)
	entry := zapcore.Entry{Time: time.Now(), Level: zapcore.InfoLevel, Message: "benchmark log"}
	var fields []zapcore.Field
	if callFields {
		fields = []zapcore.Field{String("user_id", "u1"), Int("attempt", 2)}
	}
	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		buf, err := enc.EncodeEntry(entry, fields)
		if err != nil {
			b.Fatal(err)
		}
		buf.Free()
	}
}
