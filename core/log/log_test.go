package log

import (
	"bytes"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"runtime"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/davyxu/golog"
)

func TestLoggerCallerAndFields(t *testing.T) {
	var buf bytes.Buffer
	if err := Init(Options{
		Service:  "test",
		ServerID: "s1",
		Instance: "i1",
		Level:    "debug",
		Format:   "json",
		Writer:   &buf,
	}); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = Close() })

	_, _, wantLine, _ := runtime.Caller(0)
	New("unit").Infof("hello %s", "world")

	entry := decodeEntry(t, buf.String())
	if entry["msg"] != "hello world" {
		t.Fatalf("msg = %v", entry["msg"])
	}
	if entry["service"] != "test" || entry["server_id"] != "s1" || entry["instance"] != "i1" {
		t.Fatalf("base fields missing: %v", entry)
	}
	if entry["logger"] != "unit" {
		t.Fatalf("logger = %v", entry["logger"])
	}
	caller, _ := entry["caller"].(string)
	if !strings.Contains(caller, fmt.Sprintf("log_test.go:%d", wantLine+1)) {
		t.Fatalf("caller = %q, want line %d", caller, wantLine+1)
	}
}

func TestLoggerLevelFilter(t *testing.T) {
	var buf bytes.Buffer
	if err := Init(Options{Level: "info", Format: "json", Writer: &buf}); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = Close() })

	if New("unit").DebugEnabled() {
		t.Fatal("debug should be disabled")
	}
	New("unit").Debugf("hidden")
	New("unit").Infof("shown")

	text := buf.String()
	if strings.Contains(text, "hidden") {
		t.Fatalf("debug should be filtered: %s", text)
	}
	if !strings.Contains(text, "shown") {
		t.Fatalf("info missing: %s", text)
	}
}

func TestRedirectCellnet(t *testing.T) {
	var buf bytes.Buffer
	if err := Init(Options{Level: "debug", Format: "json", Writer: &buf}); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = Close() })

	name := fmt.Sprintf("logx-cellnet-%d", time.Now().UnixNano())
	cellnetLog := golog.New(name)
	RedirectCellnet()

	_, _, wantLine, _ := runtime.Caller(0)
	cellnetLog.Infof("cellnet message %d", 7)

	entry := decodeEntry(t, buf.String())
	if entry["msg"] != "cellnet message 7" {
		t.Fatalf("msg = %v", entry["msg"])
	}
	if entry["logger"] != name {
		t.Fatalf("logger = %v", entry["logger"])
	}
	caller, _ := entry["caller"].(string)
	if !strings.Contains(caller, fmt.Sprintf("log_test.go:%d", wantLine+1)) {
		t.Fatalf("caller = %q, want line %d", caller, wantLine+1)
	}
}

func TestLokiPush(t *testing.T) {
	var mu sync.Mutex
	var body []byte
	received := make(chan struct{}, 1)
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		defer r.Body.Close()
		data := new(bytes.Buffer)
		_, _ = data.ReadFrom(r.Body)
		mu.Lock()
		body = data.Bytes()
		mu.Unlock()
		w.WriteHeader(http.StatusNoContent)
		select {
		case received <- struct{}{}:
		default:
		}
	}))
	defer server.Close()

	var local bytes.Buffer
	if err := Init(Options{
		Service:  "test",
		ServerID: "s1",
		Instance: "i1",
		Level:    "debug",
		Format:   "json",
		Writer:   &local,
		Loki: LokiOptions{
			Enabled:       true,
			URL:           server.URL,
			BatchSize:     1,
			FlushInterval: time.Hour,
			Timeout:       time.Second,
			Labels:        map[string]string{"env": "test"},
		},
	}); err != nil {
		t.Fatal(err)
	}

	New("loki").Infof("loki line")
	if err := Close(); err != nil {
		t.Fatal(err)
	}
	select {
	case <-received:
	case <-time.After(2 * time.Second):
		t.Fatal("loki push not received")
	}

	mu.Lock()
	data := append([]byte(nil), body...)
	mu.Unlock()
	var push lokiPushRequest
	if err := json.Unmarshal(data, &push); err != nil {
		t.Fatalf("decode push: %v body=%s", err, data)
	}
	if len(push.Streams) != 1 {
		t.Fatalf("streams = %d", len(push.Streams))
	}
	stream := push.Streams[0]
	if stream.Stream["service"] != "test" || stream.Stream["env"] != "test" {
		t.Fatalf("labels = %v", stream.Stream)
	}
	if len(stream.Values) != 1 || !strings.Contains(stream.Values[0][1], "loki line") {
		t.Fatalf("values = %v", stream.Values)
	}
}

func decodeEntry(t *testing.T, text string) map[string]interface{} {
	t.Helper()
	line := strings.TrimSpace(text)
	if line == "" {
		t.Fatal("no log output")
	}
	var entry map[string]interface{}
	if err := json.Unmarshal([]byte(line), &entry); err != nil {
		t.Fatalf("decode log: %v: %s", err, line)
	}
	return entry
}
