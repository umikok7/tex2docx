package conversion

import (
	"strconv"

	"github.com/beevik/etree"
)

// formatWordDocument handles layout after Pandoc has emitted semantic OOXML.
// In particular, LaTeX shortstack may become a nested table: it must fit its
// enclosing cell rather than inheriting the full document width.
func formatWordDocument(data []byte) ([]byte, error) {
	doc := etree.NewDocument()
	if e := doc.ReadFromBytes(data); e != nil {
		return nil, e
	}
	for _, path := range []string{"//wp:extent", "//a:ext"} {
		for _, extent := range doc.FindElements(path) {
			x, _ := strconv.ParseFloat(extent.SelectAttrValue("cx", "0"), 64)
			y, _ := strconv.ParseFloat(extent.SelectAttrValue("cy", "0"), 64)
			if x <= 0 || y <= 0 {
				continue
			}
			scale := min(1.0, min(5580000/x, 7800000/y))
			extent.CreateAttr("cx", strconv.FormatInt(int64(x*scale), 10))
			extent.CreateAttr("cy", strconv.FormatInt(int64(y*scale), 10))
		}
	}
	for _, table := range doc.FindElements("//w:tbl") {
		width := tableWidth(table)
		properties := child(table, "w:tblPr")
		tableW := child(properties, "w:tblW")
		tableW.CreateAttr("w:w", strconv.Itoa(width))
		tableW.CreateAttr("w:type", "dxa")
		child(properties, "w:tblLayout").CreateAttr("w:type", "fixed")
		columns := table.FindElements("w:tblGrid/w:gridCol")
		total := 0
		for _, column := range columns {
			total += intAttr(column, "w:w", 0)
		}
		if total > 0 {
			for _, column := range columns {
				column.CreateAttr("w:w", strconv.Itoa(max(1, width*intAttr(column, "w:w", 0)/total)))
			}
		}
		fontSize := "21"
		if len(columns) >= 5 {
			fontSize = "20"
		}
		for _, row := range table.SelectElements("w:tr") {
			child(child(row, "w:trPr"), "w:cantSplit")
			for _, cell := range row.SelectElements("w:tc") {
				for _, p := range cell.SelectElements("w:p") {
					pp := child(p, "w:pPr")
					if ind := pp.SelectElement("w:ind"); ind != nil {
						pp.RemoveChild(ind)
					}
					ind := pp.CreateElement("w:ind")
					ind.CreateAttr("w:firstLine", "0")
					ind.CreateAttr("w:left", "0")
					ind.CreateAttr("w:right", "0")
					spacing := child(pp, "w:spacing")
					spacing.CreateAttr("w:before", "0")
					spacing.CreateAttr("w:after", "20")
					spacing.CreateAttr("w:line", "250")
					spacing.CreateAttr("w:lineRule", "auto")
					for _, run := range p.FindElements(".//w:r") {
						setRunSize(run, fontSize)
					}
					for _, run := range p.FindElements(".//m:r") {
						setRunSize(run, fontSize)
					}
				}
			}
		}
	}
	return doc.WriteToBytes()
}
func child(parent *etree.Element, name string) *etree.Element {
	if e := parent.SelectElement(name); e != nil {
		return e
	}
	e := etree.NewElement(name)
	parent.InsertChildAt(0, e)
	return e
}
func setRunSize(run *etree.Element, size string) {
	rp := run.SelectElement("w:rPr")
	if rp == nil {
		rp = etree.NewElement("w:rPr")
		index := 0
		if run.Space == "m" && run.SelectElement("m:rPr") != nil {
			index = 1
		}
		run.InsertChildAt(index, rp)
	}
	child(rp, "w:sz").CreateAttr("w:val", size)
	child(rp, "w:szCs").CreateAttr("w:val", size)
}
func intAttr(e *etree.Element, name string, fallback int) int {
	if e == nil {
		return fallback
	}
	n, err := strconv.Atoi(e.SelectAttrValue(name, ""))
	if err != nil {
		return fallback
	}
	return n
}
func tableWidth(table *etree.Element) int {
	var parentCell *etree.Element
	for p := table.Parent(); p != nil; p = p.Parent() {
		if p.Space == "w" && p.Tag == "tc" {
			parentCell = p
			break
		}
	}
	if parentCell == nil {
		return 8787
	}
	row := parentCell.Parent()
	if row == nil {
		return 8787
	}
	parentTable := row.Parent()
	if parentTable == nil {
		return 8787
	}
	columns := parentTable.FindElements("w:tblGrid/w:gridCol")
	if len(columns) == 0 {
		return 1500
	}
	columnIndex := 0
	for _, cell := range row.SelectElements("w:tc") {
		span := intAttr(cell.FindElement("w:tcPr/w:gridSpan"), "w:val", 1)
		if cell == parentCell {
			width := 0
			for i := columnIndex; i < min(len(columns), columnIndex+span); i++ {
				width += intAttr(columns[i], "w:w", 1500)
			}
			return max(300, width-100)
		}
		columnIndex += span
	}
	return 1500
}
