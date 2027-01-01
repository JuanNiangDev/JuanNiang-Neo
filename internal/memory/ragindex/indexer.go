// Package ragindex 将 Memory V2 的 Indexer 窄接口适配到 RAG-Service。
package ragindex

import (
	"context"
	"fmt"

	caller "JuanNiang-Neo/infrastructure/rag/handler"
	"JuanNiang-Neo/internal/core/ragtag"
	"JuanNiang-Neo/internal/memory/service"

	"github.com/google/uuid"
)

type Indexer struct {
	client func() *caller.Client
}

func NewIndexer(client func() *caller.Client) *Indexer { return &Indexer{client: client} }

func (i *Indexer) Upsert(ctx context.Context, namespace, id, content string) error {
	cli := i.client()
	if cli == nil {
		return fmt.Errorf("rag client unavailable")
	}
	tag, err := uuid.Parse(id)
	if err != nil {
		return err
	}
	_, err = cli.UpsertNamespace(ctx, ragtag.ScoopMemory, namespace, tag, content)
	return err
}

func (i *Indexer) Delete(ctx context.Context, namespace, id string) error {
	cli := i.client()
	if cli == nil {
		return fmt.Errorf("rag client unavailable")
	}
	tag, err := uuid.Parse(id)
	if err != nil {
		return err
	}
	return cli.DeleteNamespace(ctx, ragtag.ScoopMemory, namespace, tag)
}

func (i *Indexer) Search(ctx context.Context, namespace, query string, limit int) ([]service.DenseHit, error) {
	cli := i.client()
	if cli == nil {
		return nil, fmt.Errorf("rag client unavailable")
	}
	hits, err := cli.SearchNamespace(ctx, ragtag.ScoopMemory, namespace, query, limit, nil)
	if err != nil {
		return nil, err
	}
	out := make([]service.DenseHit, 0, len(hits))
	for _, hit := range hits {
		out = append(out, service.DenseHit{ID: hit.Tag.String(), Score: hit.Score})
	}
	return out, nil
}
