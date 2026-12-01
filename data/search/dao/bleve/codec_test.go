package bleve

import (
	"encoding/json"
	"slices"
	"testing"

	"github.com/blevesearch/bleve/v2"
	"github.com/blevesearch/bleve/v2/mapping"

	"github.com/pydio/cells/v4/common/proto/idm"
	"github.com/pydio/cells/v4/common/proto/service"
	"github.com/pydio/cells/v4/common/proto/tree"
	"github.com/pydio/cells/v4/common/utils/configx"
)

func TestGlobalSearch(t *testing.T) {
	allow := &service.ResourcePolicy{Action: service.ResourcePolicyAction_READ, Subject: "*", Effect: service.ResourcePolicy_allow}
	admin := &service.ResourcePolicy{Action: service.ResourcePolicyAction_READ, Subject: "profile:admin", Effect: service.ResourcePolicy_allow}
	deny := &service.ResourcePolicy{Action: service.ResourcePolicyAction_READ, Subject: "user:guest", Effect: service.ResourcePolicy_deny}
	namespace := func(typ string, indexed bool, policies ...*service.ResourcePolicy) *idm.UserMetaNamespace {
		return &idm.UserMetaNamespace{Indexable: indexed, JsonDefinition: `{"type":"` + typ + `"}`, Policies: policies}
	}
	namespaces := map[string]*idm.UserMetaNamespace{
		"usermeta-readme":   namespace("textarea", true, allow),
		"usermeta-tags":     namespace("tags", true, allow),
		"usermeta-disabled": namespace("string", false, allow),
		"usermeta-private":  namespace("string", true, admin),
		"usermeta-denied":   namespace("string", true, allow, deny),
		"usermeta-unset":    namespace("string", true),
		"usermeta-count":    namespace("integer", true, allow),
		"reserved":          namespace("string", true, allow),
	}
	config := configx.New()
	// The query must still be able to find Readmes with body indexing off.
	if err := config.Val("indexContent").Set(false); err != nil {
		t.Fatal(err)
	}
	codec := &Codec{queryConfig: config, queryNamespaces: func() map[string]*idm.UserMetaNamespace { return namespaces }}
	model, _ := codec.GetModel(config)
	indexMapping := bleve.NewIndexMapping()
	indexMapping.AddDocumentMapping("node", model.(*mapping.DocumentMapping))
	idx, err := bleve.NewMemOnly(indexMapping)
	if err != nil {
		t.Fatal(err)
	}
	defer idx.Close()

	// Index the same node type and Meta map used by a live search index.
	add := func(id, folder, basename, content string, meta map[string]interface{}) {
		t.Helper()
		node := &tree.IndexableNode{
			Node:     tree.Node{Path: folder + basename, Uuid: id},
			Basename: basename, TextContent: content, Meta: meta, NodeType: "file",
		}
		if err := idx.Index(id, node); err != nil {
			t.Fatal(err)
		}
	}
	add("name", "documents/", "nozzle.stl", "", nil)
	add("contents", "documents/", "instructions.txt", "check the nozzle before printing", nil)
	add("readme", "documents/", "spacer.stl", "", map[string]interface{}{"usermeta-readme": "Printed in PETG.\nNozzle temperature: 235 C."})
	add("tag", "documents/", "holder.stl", "", map[string]interface{}{"usermeta-tags": "hardware,nozzle"})
	add("multiple", "documents/", "nozzle-notes.txt", "nozzle", map[string]interface{}{"usermeta-readme": "nozzle"})
	add("other-workspace", "elsewhere/", "clip.stl", "", map[string]interface{}{"usermeta-readme": "nozzle"})
	// Verify exclusion even if old entries remain in the index.
	add("excluded", "documents/", "excluded.stl", "", map[string]interface{}{
		"usermeta-disabled": "nozzle", "usermeta-private": "nozzle", "usermeta-denied": "nozzle",
		"usermeta-unset": "nozzle", "usermeta-count": "nozzle", "reserved": "nozzle",
	})

	for _, tc := range []struct {
		name, query string
		want        []string
	}{
		{"main search box", `{"FileNameOrContent":"nozzle","PathPrefix":["documents/"]}`, []string{"contents", "multiple", "name", "readme", "tag"}},
		{"multiple words in a readme", `{"FileNameOrContent":"\"PETG temperature\"","PathPrefix":["documents/"]}`, []string{"readme"}},
		{"metadata filter still narrows results", `{"FileNameOrContent":"nozzle","FreeString":"+Meta.usermeta-readme:petg","PathPrefix":["documents/"]}`, []string{"readme"}},
		{"filename only stays filename only", `{"FileName":"nozzle","PathPrefix":["documents/"]}`, []string{"multiple", "name"}},
		{"contents only stays contents only", `{"Content":"nozzle","PathPrefix":["documents/"]}`, []string{"contents", "multiple"}},
		{"existing all-workspaces mode", `{"FileNameOrContent":"nozzle","PathPrefix":["documents/","elsewhere/"]}`, []string{"contents", "multiple", "name", "other-workspace", "readme", "tag"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			// This is the query payload SearchApi sends for the main input.
			var q tree.Query
			if err := json.Unmarshal([]byte(tc.query), &q); err != nil {
				t.Fatal(err)
			}
			req, _, err := codec.BuildQuery(&q, 0, 30, "", false)
			if err != nil {
				t.Fatal(err)
			}
			found, err := idx.Search(req.(*bleve.SearchRequest))
			if err != nil {
				t.Fatal(err)
			}
			var ids []string
			for _, hit := range found.Hits {
				ids = append(ids, hit.ID)
			}
			slices.Sort(ids)
			if !slices.Equal(ids, tc.want) {
				t.Fatalf("results = %v, want %v", ids, tc.want)
			}
		})
	}
}
