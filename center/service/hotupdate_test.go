package service

import (
	"errors"
	"testing"

	"github.com/zhenhuasu/mgame/center/model"
)

func TestClientHotUpdateAvailable(t *testing.T) {
	h := &model.HotUpdate{Version: "1.2.0", MinVersion: "1.1.0"}
	if ClientHotUpdateAvailable("", h) {
		t.Fatal("empty current version must not trigger hot update")
	}
	if ClientHotUpdateAvailable("1.0.9", h) {
		t.Fatal("version below min_version must not hot update")
	}
	if !ClientHotUpdateAvailable("1.1.0", h) {
		t.Fatal("version within range should hot update")
	}
	if ClientHotUpdateAvailable("1.2.0", h) {
		t.Fatal("current version should not hot update")
	}
}

func TestValidateHotUpdate(t *testing.T) {
	h := &model.HotUpdate{Platform: "ios", Channel: "appstore", Version: "1.1.0", MinVersion: "1.0.0", URL: "https://cdn.example.com/hot.zip", MD5: "abc", Size: 10}
	if err := validateHotUpdate(h); err != nil {
		t.Fatal(err)
	}
	h.URL = "ftp://example.com/hot.zip"
	if err := validateHotUpdate(h); !errors.Is(err, ErrBadRequest) {
		t.Fatalf("invalid url should fail, got %v", err)
	}
}
