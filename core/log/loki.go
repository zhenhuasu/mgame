package log

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"sort"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"go.uber.org/zap"
	"go.uber.org/zap/zapcore"
)

type lokiEntry struct {
	ts   time.Time
	line string
}

type lokiClient struct {
	url            string
	labels         map[string]string
	batchSize      int
	flushInterval  time.Duration
	timeout        time.Duration
	maxRetries     int
	maxPending     int
	retryBaseDelay time.Duration
	errorLog       *zap.Logger
	httpClient     *http.Client

	mu      sync.Mutex
	pending []lokiEntry
	dropped atomic.Uint64

	flushMu sync.Mutex
	flushCh chan struct{}
	stop    chan struct{}
	done    chan struct{}
	once    sync.Once
}

func newLokiClient(opts LokiOptions, service, serverID, instance string, errorLog *zap.Logger) (*lokiClient, error) {
	parsed, err := url.Parse(opts.URL)
	if err != nil {
		return nil, fmt.Errorf("parse log.loki.url: %w", err)
	}
	if parsed.Scheme != "http" && parsed.Scheme != "https" {
		return nil, fmt.Errorf("log.loki.url must use http or https, got %q", parsed.Scheme)
	}
	if parsed.Host == "" {
		return nil, fmt.Errorf("log.loki.url host required")
	}

	labels := make(map[string]string, len(opts.Labels)+3)
	for key, value := range opts.Labels {
		if key != "" {
			labels[key] = value
		}
	}
	if service != "" {
		labels["service"] = service
	}
	if serverID != "" {
		labels["server_id"] = serverID
	}
	if instance != "" {
		labels["instance"] = instance
	}

	client := &lokiClient{
		url:            opts.URL,
		labels:         labels,
		batchSize:      opts.BatchSize,
		flushInterval:  opts.FlushInterval,
		timeout:        opts.Timeout,
		maxRetries:     opts.MaxRetries,
		maxPending:     opts.MaxPending,
		retryBaseDelay: opts.RetryBaseDelay,
		errorLog:       errorLog,
		httpClient:     &http.Client{Timeout: opts.Timeout},
		flushCh:        make(chan struct{}, 1),
		stop:           make(chan struct{}),
		done:           make(chan struct{}),
	}
	go client.run()
	return client, nil
}

func (c *lokiClient) run() {
	defer close(c.done)
	ticker := time.NewTicker(c.flushInterval)
	defer ticker.Stop()
	for {
		select {
		case <-ticker.C:
			_ = c.Flush()
		case <-c.flushCh:
			_ = c.Flush()
		case <-c.stop:
			_ = c.Flush()
			return
		}
	}
}

func (c *lokiClient) Add(ts time.Time, line string) {
	if line == "" {
		return
	}
	if ts.IsZero() {
		ts = time.Now()
	}

	c.mu.Lock()
	if len(c.pending) >= c.maxPending {
		c.mu.Unlock()
		dropped := c.dropped.Add(1)
		if dropped == 1 || dropped%1000 == 0 {
			c.warn("loki queue full; dropping logs", zap.Uint64("dropped", dropped))
		}
		return
	}
	c.pending = append(c.pending, lokiEntry{ts: ts, line: line})
	full := len(c.pending) >= c.batchSize
	c.mu.Unlock()

	if full {
		select {
		case c.flushCh <- struct{}{}:
		default:
		}
	}
}

func (c *lokiClient) Flush() error {
	c.flushMu.Lock()
	defer c.flushMu.Unlock()

	c.mu.Lock()
	if len(c.pending) == 0 {
		c.mu.Unlock()
		return nil
	}
	batch := c.pending
	c.pending = nil
	c.mu.Unlock()

	sort.SliceStable(batch, func(i, j int) bool {
		return batch[i].ts.Before(batch[j].ts)
	})
	values := make([][2]string, 0, len(batch))
	for _, entry := range batch {
		values = append(values, [2]string{strconv.FormatInt(entry.ts.UnixNano(), 10), entry.line})
	}
	body, err := json.Marshal(lokiPushRequest{
		Streams: []lokiStream{{
			Stream: c.labels,
			Values: values,
		}},
	})
	if err != nil {
		c.warn("marshal loki batch failed", zap.Int("entries", len(batch)), zap.Error(err))
		return err
	}

	var pushErr error
	for attempt := 0; attempt <= c.maxRetries; attempt++ {
		if pushErr = c.push(body); pushErr == nil {
			return nil
		}
		if attempt < c.maxRetries {
			time.Sleep(c.retryDelay(attempt))
		}
	}
	c.warn("loki push failed", zap.Int("entries", len(batch)), zap.Error(pushErr))
	return pushErr
}

func (c *lokiClient) push(body []byte) error {
	ctx, cancel := context.WithTimeout(context.Background(), c.timeout)
	defer cancel()

	req, err := http.NewRequestWithContext(ctx, http.MethodPost, c.url, bytes.NewReader(body))
	if err != nil {
		return err
	}
	req.Header.Set("Content-Type", "application/json")
	resp, err := c.httpClient.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()

	if resp.StatusCode < http.StatusOK || resp.StatusCode >= http.StatusMultipleChoices {
		data, _ := io.ReadAll(io.LimitReader(resp.Body, 512))
		return fmt.Errorf("loki push status %d: %s", resp.StatusCode, strings.TrimSpace(string(data)))
	}
	_, _ = io.Copy(io.Discard, resp.Body)
	return nil
}

func (c *lokiClient) retryDelay(attempt int) time.Duration {
	delay := c.retryBaseDelay << attempt
	if delay > 2*time.Second {
		return 2 * time.Second
	}
	return delay
}

func (c *lokiClient) warn(message string, fields ...zap.Field) {
	if c.errorLog == nil {
		return
	}
	c.errorLog.Warn(message, fields...)
}

func (c *lokiClient) Close() error {
	var err error
	c.once.Do(func() {
		close(c.stop)
		<-c.done
		err = c.Flush()
	})
	return err
}

type lokiCore struct {
	enabler zapcore.LevelEnabler
	encoder zapcore.Encoder
	client  *lokiClient
	fields  []zapcore.Field
}

func newLokiCore(enabler zapcore.LevelEnabler, encoder zapcore.Encoder, client *lokiClient, fields []zapcore.Field) zapcore.Core {
	return &lokiCore{
		enabler: enabler,
		encoder: encoder,
		client:  client,
		fields:  append([]zapcore.Field(nil), fields...),
	}
}

func (c *lokiCore) Enabled(level zapcore.Level) bool {
	return c.enabler.Enabled(level)
}

func (c *lokiCore) With(fields []zapcore.Field) zapcore.Core {
	all := make([]zapcore.Field, 0, len(c.fields)+len(fields))
	all = append(all, c.fields...)
	all = append(all, fields...)
	return &lokiCore{
		enabler: c.enabler,
		encoder: c.encoder.Clone(),
		client:  c.client,
		fields:  all,
	}
}

func (c *lokiCore) Check(entry zapcore.Entry, checked *zapcore.CheckedEntry) *zapcore.CheckedEntry {
	if c.Enabled(entry.Level) {
		return checked.AddCore(entry, c)
	}
	return checked
}

func (c *lokiCore) Write(entry zapcore.Entry, fields []zapcore.Field) error {
	all := make([]zapcore.Field, 0, len(c.fields)+len(fields))
	all = append(all, c.fields...)
	all = append(all, fields...)
	buf, err := c.encoder.EncodeEntry(entry, all)
	if err != nil {
		return err
	}
	line := strings.TrimRight(buf.String(), "\r\n")
	buf.Free()
	c.client.Add(entry.Time, line)
	return nil
}

func (c *lokiCore) Sync() error {
	return c.client.Flush()
}

type lokiPushRequest struct {
	Streams []lokiStream `json:"streams"`
}

type lokiStream struct {
	Stream map[string]string `json:"stream"`
	Values [][2]string       `json:"values"`
}
