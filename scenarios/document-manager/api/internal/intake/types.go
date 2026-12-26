package intake

import (
	"context"
	"time"
)

type Document struct {
	ID            string
	ContentSHA256 string
	SourceName    string
	DetectedMIME  string
	PDFType       string
	PDFConfidence float64
	PrivacyClass  string
	CreatedAt     time.Time
}

type IngestInput struct {
	Content      []byte
	SourceName   string
	PrivacyClass string
}

type TypeVerdict struct {
	MIME, PDFType string
	Confidence    float64
}

type Repository interface {
	Create(context.Context, Document) (Document, error)
	Get(context.Context, string) (Document, error)
	List(context.Context, int) ([]Document, error)
	ListSources(context.Context) ([]string, error)
	FindByHash(context.Context, string) (Document, error)
}

type FileStore interface {
	Put(ctx context.Context, key string, data []byte) (string, error)
}

type PDFClassifier interface {
	Classify(ctx context.Context, path string) (TypeVerdict, error)
}
