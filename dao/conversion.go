package dao

import (
	"encoding/json"
	"os"
	"path/filepath"
	"regexp"
	"sync"

	"tex2docx-server/errs"
	"tex2docx-server/model"
)

type ConversionDAO interface {
	Save(*model.Conversion) error
	Get(string) (*model.Conversion, error)
	List() ([]*model.Conversion, error)
	Dir(string) string
	Delete(string) error
}
type fileDAO struct {
	root string
	mu   sync.Mutex
}

var validID = regexp.MustCompile(`^[0-9a-f]{32}$`)

func NewConversionDAO(root string) ConversionDAO { return &fileDAO{root: root} }
func (d *fileDAO) Dir(id string) string {
	if !validID.MatchString(id) {
		return ""
	}
	return filepath.Join(d.root, id)
}
func (d *fileDAO) Save(v *model.Conversion) error {
	d.mu.Lock()
	defer d.mu.Unlock()
	dir := d.Dir(v.ID)
	if dir == "" {
		return errs.NotFound()
	}
	if e := os.MkdirAll(dir, 0700); e != nil {
		return e
	}
	b, e := json.MarshalIndent(v, "", "  ")
	if e != nil {
		return e
	}
	if e = os.WriteFile(filepath.Join(dir, "job.json.tmp"), b, 0600); e != nil {
		return e
	}
	return os.Rename(filepath.Join(dir, "job.json.tmp"), filepath.Join(dir, "job.json"))
}
func (d *fileDAO) Get(id string) (*model.Conversion, error) {
	d.mu.Lock()
	defer d.mu.Unlock()
	dir := d.Dir(id)
	if dir == "" {
		return nil, errs.NotFound()
	}
	b, e := os.ReadFile(filepath.Join(dir, "job.json"))
	if os.IsNotExist(e) {
		return nil, errs.NotFound()
	}
	if e != nil {
		return nil, e
	}
	var v model.Conversion
	e = json.Unmarshal(b, &v)
	return &v, e
}
func (d *fileDAO) List() ([]*model.Conversion, error) {
	entries, e := os.ReadDir(d.root)
	if e != nil {
		return nil, e
	}
	out := []*model.Conversion{}
	for _, entry := range entries {
		if !entry.IsDir() {
			continue
		}
		v, e := d.Get(entry.Name())
		if e == nil {
			out = append(out, v)
		}
	}
	return out, nil
}
func (d *fileDAO) Delete(id string) error {
	d.mu.Lock()
	defer d.mu.Unlock()
	p := d.Dir(id)
	if p == "" {
		return errs.NotFound()
	}
	return os.RemoveAll(p)
}
