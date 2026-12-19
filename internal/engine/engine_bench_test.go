package engine_test

import (
	"testing"

	"github.com/t128n/ultrakey/internal/engine"
)

func BenchmarkHandlePassPair(b *testing.B) {
	eng, err := engine.New(baseConfig())
	if err != nil {
		b.Fatal(err)
	}
	down := engine.Event{Kind: engine.KeyDown, Key: kK, DeviceID: "bench", Origin: engine.Physical}
	up := engine.Event{Kind: engine.KeyUp, Key: kK, DeviceID: "bench", Origin: engine.Physical}
	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		eng.Handle(down)
		eng.Handle(up)
	}
}
