package fork

import (
	"context"
	"testing"

	"github.com/pydio/cells/v4/common"
	"github.com/pydio/cells/v4/common/registry"
	"github.com/pydio/cells/v4/common/registry/util"
	"github.com/pydio/cells/v4/common/runtime"
)

func TestSearchForkKeepsControlTagInRegistry(t *testing.T) {
	name := common.ServiceGrpcNamespace_ + common.ServiceSearch
	wrapped := NewServer(context.Background(), name)
	item := util.ToItem(util.ToProtoItem(wrapped))

	if got, want := item.Metadata()[runtime.NodeMetaForkStartTag], "s:^"+name+"$"; got != want {
		t.Fatalf("fork tag exposed by registry = %q, want %q", got, want)
	}
	if got := item.Metadata()[registry.MetaStatusKey]; got != string(registry.StatusStopped) {
		t.Fatalf("initial fork status = %q, want %q", got, registry.StatusStopped)
	}
	if item.ID() != wrapped.ID() || item.Name() != "fork" {
		t.Fatalf("registry lost the dedicated fork identity: %s (%s)", item.ID(), item.Name())
	}
}
