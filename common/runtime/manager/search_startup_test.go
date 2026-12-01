package manager

import (
	"context"
	"testing"

	"github.com/pydio/cells/v4/common"
	"github.com/pydio/cells/v4/common/config"
	"github.com/pydio/cells/v4/common/config/memory"
	"github.com/pydio/cells/v4/common/server/fork"
	"github.com/pydio/cells/v4/common/utils/configx"
)

func TestSearchStartupHonorsSavedPreference(t *testing.T) {
	config.Register(memory.New(configx.WithJSON()))
	name := common.ServiceGrpcNamespace_ + common.ServiceSearch
	search := fork.NewServer(context.Background(), name)
	other := fork.NewServer(context.Background(), "pydio.grpc.jobs")
	if searchDisabledAtStartup(search) {
		t.Fatal("missing setting should keep Search Engine on by default")
	}
	path := []string{"services", name, config.SearchServiceDisabledKey}
	if err := config.Set(true, path...); err != nil {
		t.Fatal(err)
	}
	if !searchDisabledAtStartup(search) || searchDisabledAtStartup(other) {
		t.Fatal("the startup setting should only stop the Search Engine")
	}
	if err := config.Set(false, path...); err != nil {
		t.Fatal(err)
	}
	if searchDisabledAtStartup(search) {
		t.Fatal("turning search back on must restore startup")
	}
}
