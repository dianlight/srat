package service

import (
	"runtime"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestParseGoStackLocation(t *testing.T) {
	tests := []struct {
		name     string
		in       string
		wantFile string
		wantLine int
		wantOK   bool
	}{
		{"with offset", "/app/backend/src/service/supervisor_service.go:378 +0x1e4", "/app/backend/src/service/supervisor_service.go", 378, true},
		{"without offset", "runtime/panic.go:783", "runtime/panic.go", 783, true},
		{"missing line", "runtime/panic.go", "", 0, false},
		{"non numeric line", "runtime/panic.go:abc +0x1", "", 0, false},
		{"empty", "", "", 0, false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			file, line, ok := parseGoStackLocation(tt.in)
			assert.Equal(t, tt.wantOK, ok)
			assert.Equal(t, tt.wantFile, file)
			assert.Equal(t, tt.wantLine, line)
		})
	}
}

func TestParseGoStackFunction(t *testing.T) {
	tests := []struct {
		name string
		in   string
		want string
	}{
		{"plain function", "runtime/debug.Stack()", "runtime/debug.Stack"},
		{"method receiver", "github.com/dianlight/srat/service.(*SupervisorService).networkMountShareWithRetry(0xc0001, {0xc0002, 0x3}, 0x3)", "github.com/dianlight/srat/service.(*SupervisorService).networkMountShareWithRetry"},
		{"value receiver", "pkg.Type.Method(1)", "pkg.Type.Method"},
		{"generic instantiation", "pkg.Foo[go.shape.int](0x1)", "pkg.Foo[go.shape.int]"},
		{"no arguments", "created by main.main in goroutine 1", "created by main.main in goroutine 1"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			assert.Equal(t, tt.want, parseGoStackFunction(tt.in))
		})
	}
}

func TestParseGoStackFrames(t *testing.T) {
	t.Run("empty", func(t *testing.T) {
		assert.Empty(t, parseGoStackFrames(""))
	})

	t.Run("header and malformed lines are ignored", func(t *testing.T) {
		stack := "goroutine 1 [running]:\n" +
			"not a frame\n" +
			"pkg.Func()\n" +
			"\tnot a location\n" +
			"\t/app/file.go:notanumber +0x1\n"
		assert.Empty(t, parseGoStackFrames(stack))
	})

	t.Run("real debug.Stack format trims at panic", func(t *testing.T) {
		stack := "goroutine 1 [running]:\n" +
			"runtime/debug.Stack()\n" +
			"\t/usr/local/go/src/runtime/debug/stack.go:26 +0x64\n" +
			"main.main.func1()\n" +
			"\t/app/main.go:17 +0x20\n" +
			"panic({0x1, 0x2})\n" +
			"\t/usr/local/go/src/runtime/panic.go:859 +0x120\n" +
			"main.crash()\n" +
			"\t/app/main.go:11 +0x4\n"

		frames := parseGoStackFrames(stack)
		require.NotEmpty(t, frames)
		assert.Equal(t, "main.crash", frames[0].Function, "recovery machinery must be trimmed")
		assert.Equal(t, "main.crash", frames[len(frames)-1].Function)
	})

	t.Run("keeps the frame after gopanic", func(t *testing.T) {
		stack := "goroutine 1 [running]:\n" +
			"runtime/debug.Stack()\n" +
			"\t/usr/local/go/src/runtime/debug/stack.go:26 +0x5e\n" +
			"events.(*EventBus).emit.func1.1()\n" +
			"\t/app/events/event_bus.go:319 +0x1a4\n" +
			"runtime.gopanic({0x3, 0x4})\n" +
			"\t/usr/local/go/src/runtime/panic.go:615 +0x1a\n" +
			"panic({0x1, 0x2})\n" +
			"\t/usr/local/go/src/runtime/panic.go:783 +0x132\n" +
			"service.(*SupervisorService).networkMountShareWithRetry(0x1)\n" +
			"\t/app/service/supervisor_service.go:378 +0x1e4\n"

		frames := parseGoStackFrames(stack)
		require.NotEmpty(t, frames)
		assert.Equal(t, runtime.Frame{
			Function: "service.(*SupervisorService).networkMountShareWithRetry",
			File:     "/app/service/supervisor_service.go",
			Line:     378,
		}, frames[len(frames)-1])
		for _, frame := range frames {
			assert.NotEqual(t, "runtime.gopanic", frame.Function)
		}
	})
}
