package discover

import (
	"reflect"
	"testing"

	"github.com/zhenhuasu/mgame/core/registry"
)

func TestInstanceAddrsFiltersServerID(t *testing.T) {
	insts := []registry.Instance{
		{Service: "game", ServerID: "1", ID: "a", Addr: "127.0.0.1:1"},
		{Service: "game", ServerID: "2", ID: "b", Addr: "127.0.0.1:2"},
		{Service: "game", ServerID: "1", ID: "c", Addr: "127.0.0.1:3"},
	}
	got := instanceAddrs(insts, "1")
	want := []string{"127.0.0.1:1", "127.0.0.1:3"}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("addrs = %v, want %v", got, want)
	}
}
