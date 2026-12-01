package rest

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"regexp"
	"strings"
	"time"

	restful "github.com/emicklei/go-restful/v3"

	"github.com/pydio/cells/v4/common"
	"github.com/pydio/cells/v4/common/auth/claim"
	"github.com/pydio/cells/v4/common/broker"
	"github.com/pydio/cells/v4/common/client/grpc"
	"github.com/pydio/cells/v4/common/config"
	pb "github.com/pydio/cells/v4/common/proto/registry"
	protosync "github.com/pydio/cells/v4/common/proto/sync"
	"github.com/pydio/cells/v4/common/registry"
	"github.com/pydio/cells/v4/common/runtime"
	"github.com/pydio/cells/v4/common/runtime/manager"
	"github.com/pydio/cells/v4/common/service"
	"github.com/pydio/cells/v4/common/service/context/metadata"
)

const searchServiceName = common.ServiceGrpcNamespace_ + common.ServiceSearch
const documentsSource = "documents"

type searchEngineState struct {
	Running             bool   `json:"running"`
	CanControl          bool   `json:"canControl"`
	CanReindexDocuments bool   `json:"canReindexDocuments"`
	IndexContent        bool   `json:"indexContent"`
	PlainTextExtensions string `json:"plainTextExtensions"`
}

type searchEngineAction struct {
	Action              string `json:"action"`
	IndexContent        *bool  `json:"indexContent"`
	PlainTextExtensions string `json:"plainTextExtensions"`
}

func searchEngineAdmin(req *restful.Request, resp *restful.Response) (claim.Claims, bool) {
	claims, ok := req.Request.Context().Value(claim.ContextKey).(claim.Claims)
	if !ok || claims.Name == "" {
		writeSearchEngineError(resp, http.StatusUnauthorized, "Sign in as an administrator")
		return claims, false
	}
	if claims.Profile != common.PydioProfileAdmin {
		writeSearchEngineError(resp, http.StatusForbidden, "Search Engine settings require an administrator")
		return claims, false
	}
	return claims, true
}

func writeSearchEngineError(resp *restful.Response, status int, message string) {
	_ = resp.WriteHeaderAndJson(status, map[string]string{"message": message}, restful.MIME_JSON)
}

func searchEngineSnapshot(ctx context.Context) (searchEngineState, string, error) {
	var state searchEngineState
	cfg := config.Get("services", searchServiceName)
	state.IndexContent = cfg.Val("indexContent").Bool()
	state.PlainTextExtensions = cfg.Val("plainTextExtensions").String()
	if ds, err := config.GetSourceInfoByName(documentsSource); err == nil {
		state.CanReindexDocuments = !ds.Disabled && !ds.IsInternal()
	}

	reg, err := registry.OpenRegistry(ctx, runtime.RegistryURL())
	if err != nil {
		return state, "", err
	}
	defer reg.Close()
	items, err := reg.List(registry.WithType(pb.ItemType_SERVICE), registry.WithName(searchServiceName))
	if err != nil {
		return state, "", err
	}
	for _, item := range items {
		if item.Name() == searchServiceName && item.Metadata()[registry.MetaStatusKey] == string(registry.StatusReady) &&
			len(reg.ListAdjacentItems(item, registry.WithType(pb.ItemType_SERVER))) > 0 {
			state.Running = true
			break
		}
	}

	// Control only the dedicated parent fork, not the child's shared gRPC listener.
	// That parent remains registered even when its child has been stopped.
	tag := "s:^" + searchServiceName + "$"
	forks, err := reg.List(registry.WithType(pb.ItemType_SERVER), registry.WithMeta(runtime.NodeMetaForkStartTag, tag))
	if err != nil {
		return state, "", err
	}
	target := searchForkTarget(forks)
	state.CanControl = target != ""
	return state, target, nil
}

func searchForkTarget(items []registry.Item) string {
	tag := "s:^" + searchServiceName + "$"
	var target string
	for _, item := range items {
		if item.Name() != "fork" || item.Metadata()[runtime.NodeMetaForkStartTag] != tag {
			continue
		}
		if target != "" {
			return "" // Ambiguous, so do not stop or start anything.
		}
		target = item.ID()
	}
	return target
}

// RegisterRoutes adds the fork's admin-only Search Engine API to the config service.
func (h *Handler) RegisterRoutes(ws *restful.WebService) {
	ws.Route(ws.GET("/search-engine").To(h.GetSearchEngine))
	ws.Route(ws.POST("/search-engine").To(h.UpdateSearchEngine))
}

func (h *Handler) GetSearchEngine(req *restful.Request, resp *restful.Response) {
	if _, ok := searchEngineAdmin(req, resp); !ok {
		return
	}
	ctx, cancel := context.WithTimeout(req.Request.Context(), 5*time.Second)
	defer cancel()
	state, _, err := searchEngineSnapshot(ctx)
	if err != nil {
		service.RestError503(req, resp, err)
		return
	}
	resp.Header().Set("Cache-Control", "no-store")
	_ = resp.WriteAsJson(state)
}

func (h *Handler) UpdateSearchEngine(req *restful.Request, resp *restful.Response) {
	claims, ok := searchEngineAdmin(req, resp)
	if !ok {
		return
	}
	var input searchEngineAction
	decoder := json.NewDecoder(http.MaxBytesReader(resp, req.Request.Body, 4096))
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(&input); err != nil || decoder.Decode(new(json.RawMessage)) != io.EOF {
		writeSearchEngineError(resp, http.StatusBadRequest, "Invalid search engine request")
		return
	}
	if input.Action == "save" {
		extensions, err := normalizeSearchExtensions(input.PlainTextExtensions)
		if err != nil || input.IndexContent == nil {
			if err == nil {
				err = errors.New("missing Index Contents setting")
			}
			writeSearchEngineError(resp, http.StatusBadRequest, err.Error())
			return
		}
		if err := saveSearchSettings(claims.Name, *input.IndexContent, extensions); err != nil {
			service.RestError500(req, resp, err)
			return
		}
		_ = resp.WriteAsJson(map[string]bool{"saved": true})
		return
	}
	if input.Action != manager.CommandStart && input.Action != manager.CommandStop && input.Action != "reindex" {
		writeSearchEngineError(resp, http.StatusBadRequest, "Unknown search engine action")
		return
	}

	ctx, cancel := context.WithTimeout(req.Request.Context(), 12*time.Second)
	defer cancel()
	state, target, err := searchEngineSnapshot(ctx)
	if err != nil {
		service.RestError503(req, resp, err)
		return
	}
	if input.Action == "reindex" {
		if !state.Running || !state.CanReindexDocuments {
			writeSearchEngineError(resp, http.StatusConflict, "Search Engine must be running and Documents must be available")
			return
		}
		client := protosync.NewSyncEndpointClient(grpc.GetClientConnFromCtx(h.MainCtx, searchServiceName))
		// A non-empty path reindexes only Documents and never clears the whole search index.
		result, err := client.TriggerResync(metadata.WithUserNameMetadata(ctx, common.PydioSystemUsername), &protosync.ResyncRequest{Path: documentsSource})
		if err != nil {
			service.RestError503(req, resp, err)
			return
		}
		if !result.GetSuccess() {
			writeSearchEngineError(resp, http.StatusServiceUnavailable, "Search Engine did not accept the reindex request")
			return
		}
	} else {
		if !state.CanControl {
			writeSearchEngineError(resp, http.StatusConflict, "Cannot identify a single Search Engine process")
			return
		}
		start := input.Action == manager.CommandStart
		if state.Running == start {
			if _, err := saveSearchServiceEnabled(claims.Name, start); err != nil {
				service.RestError500(req, resp, err)
				return
			}
			_ = resp.WriteAsJson(state)
			return
		}
		b := broker.Default()
		if b == nil {
			service.RestError503(req, resp, errors.New("service control is unavailable"))
			return
		}
		restore, err := saveSearchServiceEnabled(claims.Name, start)
		if err != nil {
			service.RestError500(req, resp, err)
			return
		}
		if err := b.PublishRaw(ctx, common.TopicRegistryCommand, []byte("cmd"), map[string]string{
			"command": input.Action, "itemName": target,
		}); err != nil {
			service.RestError503(req, resp, errors.Join(err, restore()))
			return
		}
	}
	_ = resp.WriteHeaderAndJson(http.StatusAccepted, map[string]bool{"accepted": true}, restful.MIME_JSON)
}

var searchExtension = regexp.MustCompile(`^[a-z0-9][a-z0-9_-]{0,31}$`)

func normalizeSearchExtensions(value string) (string, error) {
	if len(value) > 512 {
		return "", errors.New("extension list is too long")
	}
	var extensions []string
	seen := make(map[string]bool)
	for _, extension := range strings.Split(value, ",") {
		extension = strings.TrimPrefix(strings.ToLower(strings.TrimSpace(extension)), ".")
		if extension == "" {
			continue
		}
		if !searchExtension.MatchString(extension) {
			return "", fmt.Errorf("invalid plain-text extension: %q", extension)
		}
		if !seen[extension] {
			extensions = append(extensions, extension)
			seen[extension] = true
		}
	}
	return strings.Join(extensions, ","), nil
}

func saveSearchSettings(user string, enabled bool, extensions string) error {
	path := []string{"services", searchServiceName}
	cfg := config.Get(path...)
	old := cfg.Val("indexContent").Interface()
	oldExt := cfg.Val("plainTextExtensions").Interface()
	if err := cfg.Val("indexContent").Set(enabled); err != nil {
		return err
	}
	if err := cfg.Val("plainTextExtensions").Set(extensions); err != nil {
		_ = cfg.Val("indexContent").Set(old)
		return err
	}
	if err := config.Save(user, "Update search engine content indexing"); err != nil {
		_ = cfg.Val("indexContent").Set(old)
		_ = cfg.Val("plainTextExtensions").Set(oldExt)
		return err
	}
	return nil
}

// saveSearchServiceEnabled persists the startup preference before requesting a live change.
func saveSearchServiceEnabled(user string, enabled bool) (restore func() error, err error) {
	path := []string{"services", searchServiceName, config.SearchServiceDisabledKey}
	value := config.Get(path...)
	if value.Bool() == !enabled {
		return func() error { return nil }, nil
	}
	old := value.Interface()
	if err := config.Set(!enabled, path...); err != nil {
		return nil, err
	}
	if err := config.Save(user, "Update Search Engine startup preference"); err != nil {
		_ = config.Set(old, path...)
		return nil, err
	}
	return func() error {
		if err := config.Set(old, path...); err != nil {
			return err
		}
		return config.Save(user, "Restore Search Engine startup preference after a failed request")
	}, nil
}
