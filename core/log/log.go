// Package log provides the shared zap-based logger for all services.
// It also adapts cellnet's golog output into zap so the whole process has one
// structured logging pipeline.
package log

import (
	"errors"
	"fmt"
	"io"
	"os"
	"runtime"
	"sort"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"go.uber.org/zap"
	"go.uber.org/zap/zapcore"
	"gopkg.in/natefinch/lumberjack.v2"
)

// Options configures the process logger.
type Options struct {
	Service    string
	ServerID   string
	Instance   string
	Level      string
	Format     string
	Fields     map[string]string
	File       FileOptions
	Loki       LokiOptions
	Writer     io.Writer
	ErrorWrite io.Writer
}

// FileOptions configures optional local file rotation.
type FileOptions struct {
	Enabled    bool
	Path       string
	MaxSizeMB  int
	MaxBackups int
	MaxAgeDays int
	Compress   bool
}

// LokiOptions configures optional direct Loki push.
type LokiOptions struct {
	Enabled        bool
	URL            string
	Labels         map[string]string
	BatchSize      int
	FlushInterval  time.Duration
	Timeout        time.Duration
	MaxRetries     int
	MaxPending     int
	RetryBaseDelay time.Duration
}

var (
	root      atomic.Pointer[zap.Logger]
	levelName atomic.Value

	resourcesMu   sync.Mutex
	activeClosers []io.Closer
)

func init() {
	levelName.Store("debug")
	root.Store(newBootstrapLogger())
}

// Init replaces the process logger with a new zap pipeline.
func Init(opts Options) error {
	opts.applyDefaults()
	if err := opts.validate(); err != nil {
		return err
	}

	level, err := parseLevel(opts.Level)
	if err != nil {
		return err
	}
	enabler := zap.NewAtomicLevelAt(level)
	encoderConfig := baseEncoderConfig()

	var encoder zapcore.Encoder
	switch opts.Format {
	case "console":
		encoder = zapcore.NewConsoleEncoder(encoderConfig)
	default:
		encoder = zapcore.NewJSONEncoder(encoderConfig)
	}

	var closers []io.Closer
	var writer zapcore.WriteSyncer
	if opts.Writer != nil {
		writer = zapcore.AddSync(opts.Writer)
	} else {
		writer = zapcore.Lock(os.Stdout)
	}

	if opts.File.Enabled {
		file := &lumberjack.Logger{
			Filename:   opts.File.Path,
			MaxSize:    opts.File.MaxSizeMB,
			MaxBackups: opts.File.MaxBackups,
			MaxAge:     opts.File.MaxAgeDays,
			Compress:   opts.File.Compress,
		}
		writer = zapcore.NewMultiWriteSyncer(writer, zapcore.AddSync(file))
		closers = append(closers, file)
	}

	fields := baseFields(opts)
	localCore := zapcore.NewCore(encoder, writer, enabler).With(fields)
	localLogger := zap.New(localCore, zap.ErrorOutput(errorOutput(opts)))

	core := zapcore.Core(localCore)
	var loki *lokiClient
	if opts.Loki.Enabled {
		loki, err = newLokiClient(opts.Loki, opts.Service, opts.ServerID, opts.Instance, localLogger)
		if err != nil {
			closeAll(closers)
			return err
		}
		lokiCore := newLokiCore(enabler, zapcore.NewJSONEncoder(encoderConfig), loki, fields)
		core = zapcore.NewTee(localCore, lokiCore)
		closers = append(closers, loki)
	}

	logger := zap.New(core, zap.ErrorOutput(errorOutput(opts)))
	oldClosers := swapResources(logger, opts.Level, closers)
	closeAll(oldClosers)
	return nil
}

// Close flushes and closes file/Loki resources, then restores a bootstrap logger.
func Close() error {
	resourcesMu.Lock()
	closers := activeClosers
	activeClosers = nil
	resourcesMu.Unlock()

	var errs []error
	if logger := root.Load(); logger != nil {
		if err := logger.Sync(); err != nil {
			errs = append(errs, err)
		}
	}
	for _, closer := range closers {
		if err := closer.Close(); err != nil {
			errs = append(errs, err)
		}
	}
	root.Store(newBootstrapLogger())
	return errors.Join(errs...)
}

// Sync flushes buffered output (including Loki batches).
func Sync() error {
	if logger := root.Load(); logger != nil {
		return logger.Sync()
	}
	return nil
}

// Logger is a named logger backed by the process-wide zap logger.
type Logger struct {
	name string
}

// New creates a named logger. It is safe to call before Init.
func New(name string) *Logger {
	return &Logger{name: name}
}

// Debugf logs at debug level.
func (l *Logger) Debugf(format string, args ...interface{}) {
	l.write(zapcore.DebugLevel, 2, format, args...)
}

// Infof logs at info level.
func (l *Logger) Infof(format string, args ...interface{}) {
	l.write(zapcore.InfoLevel, 2, format, args...)
}

// Warnf logs at warn level.
func (l *Logger) Warnf(format string, args ...interface{}) {
	l.write(zapcore.WarnLevel, 2, format, args...)
}

// Errorf logs at error level.
func (l *Logger) Errorf(format string, args ...interface{}) {
	l.write(zapcore.ErrorLevel, 2, format, args...)
}

// Fatalf logs at error level, flushes, then exits with status 1.
func (l *Logger) Fatalf(format string, args ...interface{}) {
	l.write(zapcore.ErrorLevel, 2, format, args...)
	_ = Sync()
	os.Exit(1)
}

func (l *Logger) write(level zapcore.Level, skip int, format string, args ...interface{}) {
	logger := root.Load()
	if logger == nil || !logger.Core().Enabled(level) {
		return
	}
	pc, file, line, ok := runtime.Caller(skip)
	writeEntry(level, l.name, fmt.Sprintf(format, args...), pc, file, line, ok)
}

// DebugEnabled reports whether debug logs are currently enabled.
func (l *Logger) DebugEnabled() bool {
	logger := root.Load()
	return logger != nil && logger.Core().Enabled(zapcore.DebugLevel)
}

func writeEntry(level zapcore.Level, name, message string, pc uintptr, file string, line int, ok bool) {
	logger := root.Load()
	if logger == nil {
		return
	}
	core := logger.Core()
	if name != "" {
		core = core.With([]zapcore.Field{zap.String("logger", name)})
	}
	entry := zapcore.Entry{
		Level:   level,
		Time:    time.Now(),
		Message: message,
		Caller:  zapcore.NewEntryCaller(pc, file, line, ok),
	}
	if checked := core.Check(entry, nil); checked != nil {
		checked.Write()
	}
}

func swapResources(logger *zap.Logger, level string, closers []io.Closer) []io.Closer {
	resourcesMu.Lock()
	oldClosers := activeClosers
	activeClosers = closers
	resourcesMu.Unlock()

	root.Store(logger)
	levelName.Store(strings.ToLower(level))
	return oldClosers
}

func currentLevelName() string {
	name, _ := levelName.Load().(string)
	if name == "" {
		return "debug"
	}
	return name
}

func newBootstrapLogger() *zap.Logger {
	config := baseEncoderConfig()
	core := zapcore.NewCore(
		zapcore.NewConsoleEncoder(config),
		zapcore.Lock(os.Stderr),
		zap.NewAtomicLevelAt(zapcore.DebugLevel),
	)
	return zap.New(core, zap.ErrorOutput(zapcore.Lock(os.Stderr)))
}

func errorOutput(opts Options) zapcore.WriteSyncer {
	if opts.ErrorWrite != nil {
		return zapcore.AddSync(opts.ErrorWrite)
	}
	return zapcore.Lock(os.Stderr)
}

func baseEncoderConfig() zapcore.EncoderConfig {
	return zapcore.EncoderConfig{
		TimeKey:        "ts",
		LevelKey:       "level",
		NameKey:        "logger",
		CallerKey:      "caller",
		MessageKey:     "msg",
		StacktraceKey:  "stacktrace",
		LineEnding:     zapcore.DefaultLineEnding,
		EncodeLevel:    zapcore.LowercaseLevelEncoder,
		EncodeTime:     zapcore.ISO8601TimeEncoder,
		EncodeDuration: zapcore.StringDurationEncoder,
		EncodeCaller:   zapcore.ShortCallerEncoder,
	}
}

func baseFields(opts Options) []zapcore.Field {
	fields := make([]zapcore.Field, 0, 3+len(opts.Fields))
	if opts.Service != "" {
		fields = append(fields, zap.String("service", opts.Service))
	}
	if opts.ServerID != "" {
		fields = append(fields, zap.String("server_id", opts.ServerID))
	}
	if opts.Instance != "" {
		fields = append(fields, zap.String("instance", opts.Instance))
	}
	keys := make([]string, 0, len(opts.Fields))
	for key := range opts.Fields {
		keys = append(keys, key)
	}
	sort.Strings(keys)
	for _, key := range keys {
		if key == "" {
			continue
		}
		fields = append(fields, zap.String(key, opts.Fields[key]))
	}
	return fields
}

func (o *Options) applyDefaults() {
	if o.Level == "" {
		o.Level = "debug"
	}
	if o.Format == "" {
		o.Format = "json"
	}
	o.Format = strings.ToLower(o.Format)
	o.Level = strings.ToLower(o.Level)
	if o.File.MaxSizeMB <= 0 {
		o.File.MaxSizeMB = 100
	}
	if o.File.MaxBackups <= 0 {
		o.File.MaxBackups = 10
	}
	if o.File.MaxAgeDays <= 0 {
		o.File.MaxAgeDays = 7
	}
	if o.Loki.BatchSize <= 0 {
		o.Loki.BatchSize = 200
	}
	if o.Loki.FlushInterval <= 0 {
		o.Loki.FlushInterval = time.Second
	}
	if o.Loki.Timeout <= 0 {
		o.Loki.Timeout = 3 * time.Second
	}
	if o.Loki.MaxRetries < 0 {
		o.Loki.MaxRetries = 0
	}
	if o.Loki.MaxPending <= 0 {
		o.Loki.MaxPending = o.Loki.BatchSize * 50
		if o.Loki.MaxPending < 1000 {
			o.Loki.MaxPending = 1000
		}
	}
	if o.Loki.RetryBaseDelay <= 0 {
		o.Loki.RetryBaseDelay = 100 * time.Millisecond
	}
}

func (o *Options) validate() error {
	switch strings.ToLower(o.Format) {
	case "json", "console":
	default:
		return fmt.Errorf("log format must be json|console, got %q", o.Format)
	}
	if o.File.Enabled && o.File.Path == "" {
		return fmt.Errorf("log.file.path required when log.file.enabled=true")
	}
	if o.File.MaxSizeMB < 0 || o.File.MaxBackups < 0 || o.File.MaxAgeDays < 0 {
		return fmt.Errorf("log.file rotation values must be >= 0")
	}
	if o.Loki.Enabled && o.Loki.URL == "" {
		return fmt.Errorf("log.loki.url required when log.loki.enabled=true")
	}
	return nil
}

func parseLevel(level string) (zapcore.Level, error) {
	switch strings.ToLower(level) {
	case "debug":
		return zapcore.DebugLevel, nil
	case "info":
		return zapcore.InfoLevel, nil
	case "warn":
		return zapcore.WarnLevel, nil
	case "error":
		return zapcore.ErrorLevel, nil
	default:
		return zapcore.DebugLevel, fmt.Errorf("log level must be debug|info|warn|error, got %q", level)
	}
}

func closeAll(closers []io.Closer) {
	for _, closer := range closers {
		_ = closer.Close()
	}
}
