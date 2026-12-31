// Package logx is a thin zap wrapper. It always writes to stderr, because the stdio MCP
// transport reserves stdout for JSON-RPC messages.
package logx

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"os"

	"github.com/vharaymonten/agnostic-git-mcp/pkg/errorx"
	"go.uber.org/zap"
	"go.uber.org/zap/zapcore"
)

type contextKey string

const ctxKeyRequestID contextKey = "request_id"

var logger = zap.NewNop()

// Init configures the global logger at the given level (debug, info, warn, error).
func Init(level string) error {
	lvl, err := zapcore.ParseLevel(level)
	if err != nil {
		lvl = zapcore.InfoLevel
	}
	enc := zap.NewProductionEncoderConfig()
	enc.EncodeTime = zapcore.ISO8601TimeEncoder
	core := zapcore.NewCore(zapcore.NewJSONEncoder(enc), zapcore.Lock(os.Stderr), lvl)
	logger = zap.New(core)
	return nil
}

// Sync flushes buffered log entries.
func Sync() { _ = logger.Sync() }

// WithRequestID returns a context carrying a fresh request id for log correlation.
func WithRequestID(ctx context.Context) context.Context {
	b := make([]byte, 8)
	_, _ = rand.Read(b)
	return context.WithValue(ctx, ctxKeyRequestID, hex.EncodeToString(b))
}

// DBG logs at debug level.
func DBG(ctx context.Context, msg string, kv ...any) { logger.Debug(msg, fields(ctx, kv)...) }

// INF logs at info level.
func INF(ctx context.Context, msg string, kv ...any) { logger.Info(msg, fields(ctx, kv)...) }

// WRN logs at warn level.
func WRN(ctx context.Context, msg string, kv ...any) { logger.Warn(msg, fields(ctx, kv)...) }

// ERR logs err at error level with its errorx code, op and fields.
func ERR(ctx context.Context, err error, msg string, kv ...any) {
	fs := fields(ctx, kv)
	if err != nil {
		fs = append(fs, zap.Error(err), zap.String("code", string(errorx.GetCode(err))))
		if e, ok := err.(*errorx.Error); ok {
			if e.Op != "" {
				fs = append(fs, zap.String("op", string(e.Op)))
			}
			for k, v := range e.Fields {
				fs = append(fs, zap.Any(k, v))
			}
		}
	}
	logger.Error(msg, fs...)
}

func fields(ctx context.Context, kv []any) []zap.Field {
	fs := make([]zap.Field, 0, len(kv)/2+1)
	if ctx != nil {
		if id, ok := ctx.Value(ctxKeyRequestID).(string); ok {
			fs = append(fs, zap.String(string(ctxKeyRequestID), id))
		}
	}
	for i := 0; i+1 < len(kv); i += 2 {
		key, ok := kv[i].(string)
		if !ok {
			continue
		}
		fs = append(fs, zap.Any(key, kv[i+1]))
	}
	return fs
}
