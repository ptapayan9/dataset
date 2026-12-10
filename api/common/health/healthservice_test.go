package health_test

import (
	"context"
	"testing"

	"github.com/ptapayan9/dataset/api/common/health"
	"github.com/ptapayan9/dataset/lib/reqctx"
	"github.com/ptapayan9/dataset/lib/testdb"
)

func TestPingRealDatabase(t *testing.T) {
	s := health.NewService(testdb.New(t, "health"))
	if err := s.Ping(reqctx.New(context.Background(), "r", nil, nil)); err != nil {
		t.Fatal(err)
	}
}
