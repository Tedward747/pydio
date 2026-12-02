package dao

import (
	"context"
	"os/exec"
	"testing"

	"github.com/blevesearch/bleve/v2"
	"github.com/blevesearch/bleve/v2/mapping"

	"github.com/pydio/cells/v4/common"
	"github.com/pydio/cells/v4/common/nodes"
	"github.com/pydio/cells/v4/common/proto/tree"
	"github.com/pydio/cells/v4/common/utils/configx"
	searchbleve "github.com/pydio/cells/v4/data/search/dao/bleve"
)

func TestPDFContentIndexing(t *testing.T) {
	for _, name := range []string{"pdftotext", "pdftoppm", "tesseract"} {
		if _, err := exec.LookPath(name); err != nil {
			t.Skipf("missing PDF indexing dependency: %s", name)
		}
	}
	cfg := configx.New()
	if err := cfg.Val("plainTextExtensions").Set("txt,md"); err != nil {
		t.Fatal(err)
	}
	batch := &Batch{ctx: context.Background(), stdRouter: &nodes.HandlerMock{RootDir: "testdata"}, options: BatchOptions{config: cfg}}
	load := func() *tree.IndexableNode {
		t.Helper()
		node := &tree.IndexableNode{Node: tree.Node{Uuid: "sample", Path: "search-mixed.pdf", Type: tree.NodeType_LEAF}}
		node.MustSetMeta(common.MetaNamespaceNodeName, "search-mixed.pdf")
		if err := batch.LoadIndexableNode(node, nil); err != nil {
			t.Fatal(err)
		}
		return node
	}
	if node := load(); node.TextContent != "" {
		t.Fatal("PDF content indexed with content indexing off")
	}
	if err := cfg.Val("indexContent").Set(true); err != nil {
		t.Fatal(err)
	}
	node := load()
	codec := &searchbleve.Codec{}
	model, _ := codec.GetModel(cfg)
	indexMap := bleve.NewIndexMapping()
	indexMap.AddDocumentMapping("node", model.(*mapping.DocumentMapping))
	index, err := bleve.NewMemOnly(indexMap)
	if err != nil {
		t.Fatal(err)
	}
	defer index.Close()
	if err := index.Index(node.Uuid, node); err != nil {
		t.Fatal(err)
	}
	for _, term := range []string{"native", "orchard", "blueberry"} {
		query := bleve.NewMatchQuery(term)
		query.SetField("TextContent")
		result, err := index.Search(bleve.NewSearchRequest(query))
		if err != nil {
			t.Fatal(err)
		}
		if len(result.Hits) != 1 || result.Hits[0].ID != node.Uuid {
			t.Fatalf("search for %q did not return the PDF: %v", term, result.Hits)
		}
	}
}
