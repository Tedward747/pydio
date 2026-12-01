package rest

import (
	"context"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	restful "github.com/emicklei/go-restful/v3"

	"github.com/pydio/cells/v4/common"
	"github.com/pydio/cells/v4/common/auth/claim"
	"github.com/pydio/cells/v4/common/config"
	fileconfig "github.com/pydio/cells/v4/common/config/file"
	"github.com/pydio/cells/v4/common/config/memory"
	"github.com/pydio/cells/v4/common/registry"
	"github.com/pydio/cells/v4/common/runtime"
	"github.com/pydio/cells/v4/common/utils/configx"
)

func TestNormalizeSearchExtensions(t *testing.T) {
	for _, item := range []struct {
		input, want string
		valid       bool
	}{
		{" .TXT, md,txt, log,, ", "txt,md,log", true},
		{"", "", true},
		{"../txt", "", false},
		{"*.txt", "", false},
		{"txt;log", "", false},
		{strings.Repeat("a", 513), "", false},
	} {
		got, err := normalizeSearchExtensions(item.input)
		if (err == nil) != item.valid || got != item.want {
			t.Errorf("normalizeSearchExtensions(%q) = %q, %v", item.input, got, err)
		}
	}
}

func TestSearchEngineRouteAndPermissions(t *testing.T) {
	ws := new(restful.WebService)
	ws.Path("/a/config").Consumes(restful.MIME_JSON).Produces(restful.MIME_JSON)
	(&Handler{}).RegisterRoutes(ws)
	container := restful.NewContainer()
	container.Add(ws)
	for _, test := range []struct {
		profile, action string
		want            int
	}{
		{"", "stop", http.StatusUnauthorized},
		{"standard", "reindex", http.StatusForbidden},
		{"standard", "save", http.StatusForbidden},
		{common.PydioProfileAdmin, "restart-all", http.StatusBadRequest},
	} {
		req := httptest.NewRequest("POST", "/a/config/search-engine", strings.NewReader(`{"action":"`+test.action+`"}`))
		req.Header.Set("Content-Type", restful.MIME_JSON)
		if test.profile != "" {
			req = req.WithContext(context.WithValue(req.Context(), claim.ContextKey, claim.Claims{Name: "tester", Profile: test.profile}))
		}
		rec := httptest.NewRecorder()
		container.ServeHTTP(rec, req)
		if rec.Code != test.want {
			t.Errorf("%s %s: got %d, want %d", test.profile, test.action, rec.Code, test.want)
		}
	}
}

type searchRegistryItem struct {
	id, name, tag string
}

func (i searchRegistryItem) ID() string   { return i.id }
func (i searchRegistryItem) Name() string { return i.name }
func (i searchRegistryItem) Metadata() map[string]string {
	return map[string]string{runtime.NodeMetaForkStartTag: i.tag}
}
func (i searchRegistryItem) As(interface{}) bool { return false }

func TestSearchEngineControlsOnlyDedicatedFork(t *testing.T) {
	items := []registry.Item{
		searchRegistryItem{"shared-grpc", "grpc", "s:^" + searchServiceName + "$"},
		searchRegistryItem{"other-fork", "fork", "s:^pydio.grpc.jobs$"},
		searchRegistryItem{"search-fork", "fork", "s:^" + searchServiceName + "$"},
	}
	if target := searchForkTarget(items); target != "search-fork" {
		t.Fatalf("targeted %q instead of the dedicated search fork", target)
	}
	if target := searchForkTarget(items[:2]); target != "" {
		t.Fatalf("targeted %q with no dedicated search fork", target)
	}
	if target := searchForkTarget(append(items, searchRegistryItem{"second", "fork", "s:^" + searchServiceName + "$"})); target != "" {
		t.Fatalf("targeted %q with ambiguous search forks", target)
	}
}

func TestSaveSearchEngineSettingsKeepsOtherSettings(t *testing.T) {
	config.Register(memory.New(configx.WithJSON()))
	path := []string{"services", searchServiceName}
	if err := config.Set(map[string]interface{}{"contentAnalyzer": "en", "indexContent": true}, path...); err != nil {
		t.Fatal(err)
	}
	ws := new(restful.WebService)
	ws.Path("/a/config").Consumes(restful.MIME_JSON).Produces(restful.MIME_JSON)
	(&Handler{}).RegisterRoutes(ws)
	container := restful.NewContainer()
	container.Add(ws)
	req := httptest.NewRequest("POST", "/a/config/search-engine", strings.NewReader(`{"action":"save","indexContent":false,"plainTextExtensions":".TXT, md,txt"}`))
	req.Header.Set("Content-Type", restful.MIME_JSON)
	req = req.WithContext(context.WithValue(req.Context(), claim.ContextKey, claim.Claims{Name: "tester", Profile: common.PydioProfileAdmin}))
	rec := httptest.NewRecorder()
	container.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("saving settings failed: %d: %s", rec.Code, rec.Body.String())
	}
	cfg := config.Get(path...)
	if cfg.Val("indexContent").Bool() || cfg.Val("plainTextExtensions").String() != "txt,md" || cfg.Val("contentAnalyzer").String() != "en" {
		t.Fatal("settings were not saved or unrelated settings changed")
	}
}

func TestSearchServicePreferenceSurvivesReload(t *testing.T) {
	file := filepath.Join(t.TempDir(), "pydio.json")
	if err := os.WriteFile(file, []byte("{}"), 0600); err != nil {
		t.Fatal(err)
	}
	reload := func() {
		store, err := fileconfig.New(file)
		if err != nil {
			t.Fatal(err)
		}
		config.Register(store)
	}
	path := []string{"services", searchServiceName, config.SearchServiceDisabledKey}
	reload()
	if _, err := saveSearchServiceEnabled("tester", false); err != nil {
		t.Fatal(err)
	}
	reload()
	if !config.Get(path...).Bool() {
		t.Fatal("turning search off did not survive reopening the config store")
	}
	undo, err := saveSearchServiceEnabled("tester", true)
	if err != nil {
		t.Fatal(err)
	}
	if config.Get(path...).Bool() {
		t.Fatal("turning search on did not clear the disabled setting")
	}
	if err := undo(); err != nil {
		t.Fatal(err)
	}
	reload()
	if !config.Get(path...).Bool() {
		t.Fatal("a failed service request should restore the previous setting")
	}
}
