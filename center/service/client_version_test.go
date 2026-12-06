package service

import (
	"errors"
	"testing"

	"github.com/zhenhuasu/mgame/center/model"
)

func TestValidateVersion(t *testing.T) {
	v := &model.ClientVersion{Platform: " Android ", Channel: "DEFAULT", Version: "v1.2.3", MinVersion: "1.0.0"}
	if err := validateVersion(v); err != nil {
		t.Fatal(err)
	}
	if v.Platform != "android" || v.Channel != "default" {
		t.Fatalf("normalize failed: %+v", v)
	}

	bad := &model.ClientVersion{Platform: "android", Channel: "default", Version: "1.0.0", MinVersion: "2.0.0"}
	if err := validateVersion(bad); !errors.Is(err, ErrBadRequest) {
		t.Fatalf("min_version > version should fail, got %v", err)
	}
}
