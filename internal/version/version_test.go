package version

import (
	"os"
	"path/filepath"
	"testing"

	"go.yaml.in/yaml/v4"
)

func TestHelmChartVersionsMatchCurrent(t *testing.T) {
	chartPath := filepath.Join("..", "..", "deploy", "helm", "Chart.yaml")
	data, err := os.ReadFile(chartPath)
	if err != nil {
		t.Fatalf("read %s: %v", chartPath, err)
	}

	var chart struct {
		Version    string `yaml:"version"`
		AppVersion string `yaml:"appVersion"`
	}
	if err := yaml.Unmarshal(data, &chart); err != nil {
		t.Fatalf("parse %s: %v", chartPath, err)
	}

	if chart.Version != Current {
		t.Errorf("deploy/helm/Chart.yaml version = %q, want %q (version.Current)", chart.Version, Current)
	}
	if chart.AppVersion != Current {
		t.Errorf("deploy/helm/Chart.yaml appVersion = %q, want %q (version.Current)", chart.AppVersion, Current)
	}
}
