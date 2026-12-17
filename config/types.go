package config

import (
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"time"
)

type Config struct {
	Server     Server
	Conversion Conversion
}
type Server struct{ Address string }
type Conversion struct {
	DataDir, AssetsDir, Pandoc, PDFToPPM string
	MaxUpload, MaxExpanded               int64
	MaxFiles, Workers                    int
	Timeout, Retention                   time.Duration
}

var current Config

func Init() error {
	data, err := filepath.Abs(env("DATA_DIR", "data"))
	if err != nil {
		return err
	}
	assets, err := filepath.Abs(env("ASSETS_DIR", "assets"))
	if err != nil {
		return err
	}
	current = Config{
		Server: Server{Address: env("LISTEN_ADDR", "127.0.0.1:8080")},
		Conversion: Conversion{DataDir: data, AssetsDir: assets, Pandoc: env("PANDOC_BIN", "pandoc"),
			PDFToPPM: env("PDFTOPPM_BIN", "pdftoppm"), MaxUpload: 80 << 20, MaxExpanded: 300 << 20,
			MaxFiles: 2000, Workers: 2, Timeout: 5 * time.Minute, Retention: 24 * time.Hour},
	}
	if v := os.Getenv("CONVERSION_TIMEOUT_SECONDS"); v != "" {
		n, e := strconv.Atoi(v)
		if e != nil || n < 1 {
			return fmt.Errorf("invalid CONVERSION_TIMEOUT_SECONDS")
		}
		current.Conversion.Timeout = time.Duration(n) * time.Second
	}
	return os.MkdirAll(data, 0700)
}
func GetAll() Config { return current }
func env(key, fallback string) string {
	if value := os.Getenv(key); value != "" {
		return value
	}
	return fallback
}
