package portal

import (
	"github.com/jiawei-wang-dev/WatchOps-Lite/internal/config"
	"testing"
)

func TestRegressionConfigurationBindsRerankerAndIndex(t *testing.T) {
	s := &Service{cfg: config.Default()}
	original := s.regressionConfigurationHash()
	s.cfg.Rerank.Model = "different-reranker"
	if s.regressionConfigurationHash() == original {
		t.Fatal("reranker changes reused old regression evidence")
	}
	s.cfg = config.Default()
	s.cfg.CampusPublishing.IndexName = "different-campus-index"
	if s.regressionConfigurationHash() == original {
		t.Fatal("index changes reused old regression evidence")
	}
}
