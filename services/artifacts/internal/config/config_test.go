package config_test

import (
	"os"
	"strings"
	"testing"

	"github.com/Izmno/groundwork/conf" // pragma: allowlist secret

	"github.com/Izmno/assemble/services/artifacts/internal/config" // pragma: allowlist secret
)

func validEnv() map[string]string {
	return map[string]string{
		"ARTIFACTS_DB_DSN":        "assemble:assemble@tcp(127.0.0.1:3306)/assemble?parseTime=true",
		"ARTIFACTS_S3_ENDPOINT":   "http://s3.example.com",
		"ARTIFACTS_S3_BUCKET":     "assemble-artifacts",
		"ARTIFACTS_S3_ACCESS_KEY": "assemble",
		"ARTIFACTS_S3_SECRET_KEY": "assemble-dev-secret",
	}
}

func load(t *testing.T, env map[string]string) (config.Config, error) {
	t.Helper()
	return conf.Load[config.Config](conf.Prefix("ARTIFACTS"), conf.Strict(), conf.FromMap(env))
}

func TestLoadDefaults(t *testing.T) {
	cfg, err := load(t, validEnv())
	if err != nil {
		t.Fatal(err)
	}
	if cfg.HTTP.Addr != ":8080" {
		t.Fatalf("addr %q", cfg.HTTP.Addr)
	}
	if cfg.Log.Level.String() != "INFO" {
		t.Fatalf("level %s", cfg.Log.Level)
	}
	if cfg.S3.Region != "us-east-1" || cfg.S3.PathStyle != "true" {
		t.Fatalf("s3 %+v", cfg.S3)
	}
	if cfg.MaxArtifactBytes != 10485760 || cfg.MaxTypeBytes != 1048576 {
		t.Fatalf("limits %d %d", cfg.MaxArtifactBytes, cfg.MaxTypeBytes)
	}
	if cfg.RenderCacheBytes != 67108864 {
		t.Fatalf("render cache %d", cfg.RenderCacheBytes)
	}
	if !cfg.UsePathStyle() {
		t.Fatal("path style")
	}
}

func TestLoadRejectsMissingAndInvalid(t *testing.T) {
	cases := []struct {
		name string
		mut  func(map[string]string)
		want string
	}{
		{"missing bucket", func(e map[string]string) { delete(e, "ARTIFACTS_S3_BUCKET") }, "ARTIFACTS_S3_BUCKET"},
		{"empty dsn", func(e map[string]string) { e["ARTIFACTS_DB_DSN"] = "" }, "ARTIFACTS_DB_DSN"},
		{"empty endpoint", func(e map[string]string) { e["ARTIFACTS_S3_ENDPOINT"] = "" }, "ARTIFACTS_S3_ENDPOINT"},
		{"empty access", func(e map[string]string) { e["ARTIFACTS_S3_ACCESS_KEY"] = "" }, "ARTIFACTS_S3_ACCESS_KEY"},
		{"empty secret", func(e map[string]string) { e["ARTIFACTS_S3_SECRET_KEY"] = "" }, "ARTIFACTS_S3_SECRET_KEY"},
		{"dsn shape", func(e map[string]string) { e["ARTIFACTS_DB_DSN"] = "not-a-dsn-s3cret" }, "ARTIFACTS_DB_DSN"},
		{"endpoint scheme", func(e map[string]string) { e["ARTIFACTS_S3_ENDPOINT"] = "s3.example.com" }, "ARTIFACTS_S3_ENDPOINT"},
		{"path style", func(e map[string]string) { e["ARTIFACTS_S3_PATH_STYLE"] = "yes" }, "ARTIFACTS_S3_PATH_STYLE"},
		{"empty region", func(e map[string]string) { e["ARTIFACTS_S3_REGION"] = "" }, "ARTIFACTS_S3_REGION"},
		{"unknown", func(e map[string]string) { e["ARTIFACTS_S3_BUCKETS"] = "x" }, "ARTIFACTS_S3_BUCKETS"},
		{"limit zero", func(e map[string]string) { e["ARTIFACTS_MAX_ARTIFACT_BYTES"] = "0" }, "ARTIFACTS_MAX_ARTIFACT_BYTES"},
		{"limit negative", func(e map[string]string) { e["ARTIFACTS_MAX_TYPE_BYTES"] = "-1" }, "ARTIFACTS_MAX_TYPE_BYTES"},
		{"limit text", func(e map[string]string) { e["ARTIFACTS_MAX_ARTIFACT_BYTES"] = "ten" }, "ARTIFACTS_MAX_ARTIFACT_BYTES"},
		{"cache negative", func(e map[string]string) { e["ARTIFACTS_RENDER_CACHE_BYTES"] = "-1" }, "ARTIFACTS_RENDER_CACHE_BYTES"},
		{"cache text", func(e map[string]string) { e["ARTIFACTS_RENDER_CACHE_BYTES"] = "ten" }, "ARTIFACTS_RENDER_CACHE_BYTES"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			env := validEnv()
			tc.mut(env)
			_, err := load(t, env)
			if err == nil {
				t.Fatal("expected error")
			}
			if !strings.Contains(err.Error(), tc.want) {
				t.Fatalf("%v", err)
			}
			if strings.Contains(err.Error(), "s3cret") {
				t.Fatalf("secret leaked: %v", err)
			}
		})
	}
}

func TestLoadAcceptsCacheZero(t *testing.T) {
	env := validEnv()
	env["ARTIFACTS_RENDER_CACHE_BYTES"] = "0"
	cfg, err := load(t, env)
	if err != nil {
		t.Fatal(err)
	}
	if cfg.RenderCacheBytes != 0 {
		t.Fatalf("cache %d", cfg.RenderCacheBytes)
	}
}

func TestLoadAcceptsLimitOne(t *testing.T) {
	env := validEnv()
	env["ARTIFACTS_MAX_ARTIFACT_BYTES"] = "1"
	env["ARTIFACTS_S3_PATH_STYLE"] = "false"
	cfg, err := load(t, env)
	if err != nil {
		t.Fatal(err)
	}
	if cfg.MaxArtifactBytes != 1 || cfg.UsePathStyle() {
		t.Fatalf("%+v", cfg)
	}
}

func TestLoadReadsSecretFile(t *testing.T) {
	dir := t.TempDir()
	path := dir + "/dsn"
	if err := os.WriteFile(path, []byte("assemble:assemble@tcp(127.0.0.1:3306)/assemble?parseTime=true\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	env := validEnv()
	delete(env, "ARTIFACTS_DB_DSN")
	env["ARTIFACTS_DB_DSN_FILE"] = path
	cfg, err := load(t, env)
	if err != nil {
		t.Fatal(err)
	}
	if cfg.DB.DSN == "" {
		t.Fatal("dsn")
	}
}
