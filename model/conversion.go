package model

import "time"

type Stats struct {
	SourceFiles         int `json:"source_files"`
	Images              int `json:"images"`
	PDFImages           int `json:"pdf_images"`
	MathExpressions     int `json:"math_expressions"`
	DisplayEquations    int `json:"display_equations"`
	BibliographyFiles   int `json:"bibliography_files"`
	BibliographyEntries int `json:"bibliography_entries"`
	CitedEntries        int `json:"cited_entries"`
	Tables              int `json:"tables"`
	EditableMath        int `json:"editable_math"`
}
type Conversion struct {
	ID         string    `json:"id"`
	Filename   string    `json:"filename"`
	Status     string    `json:"status"`
	Stage      string    `json:"stage"`
	MainFile   string    `json:"main_file,omitempty"`
	Candidates []string  `json:"main_candidates"`
	Warnings   []string  `json:"warnings"`
	Error      string    `json:"error,omitempty"`
	Stats      Stats     `json:"stats"`
	CreatedAt  time.Time `json:"created_at"`
	UpdatedAt  time.Time `json:"updated_at"`
}
