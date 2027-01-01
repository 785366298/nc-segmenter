package main

import (
	"fmt"
	"nc-segmenter/nc"
	"strings"
)

type source struct {
	path    string
	data    []byte
	dialect nc.Dialect
}
type row struct {
	file      int
	card      nc.Card
	detailErr error
}

func (r row) checkedByDefault() bool { return !r.card.Red() }

type model struct {
	config   nc.Config
	files    []source
	programs []*nc.Program
	rows     []row
	height   string
}

// Replace the selection only if every input has been analyzed successfully.
func (m *model) reload(files []source, height string) error {
	next := model{config: m.config, files: files, height: height}
	for i, f := range files {
		p, e := m.config.AnalyzeFile(i+1, f.path, f.data, f.dialect, height)
		if e != nil {
			return fmt.Errorf("%s\n%w", f.path, e)
		}
		next.programs = append(next.programs, p)
		for _, c := range p.Cards() {
			next.rows = append(next.rows, row{file: i, card: c})
		}
	}
	*m = next
	return nil
}
func (m *model) selection(height string, checked func(int) bool) ([]nc.Selection, error) {
	if height == "" || height != m.height {
		return nil, fmt.Errorf("填写并应用安全 Z 后再预览。请确认各文件使用相同的单位和安全回退值。")
	}
	var result []nc.Selection
	file := -1
	for i, row := range m.rows {
		if !checked(i) {
			continue
		}
		if row.detailErr != nil {
			return nil, row.detailErr
		}
		if row.file != file {
			file = row.file
			result = append(result, nc.Selection{Program: m.programs[file]})
		}
		sel := &result[len(result)-1]
		sel.Numbers = append(sel.Numbers, row.card.Number)
	}
	if len(result) == 0 {
		return nil, fmt.Errorf("请先勾选段")
	}
	return result, nil
}

func (m *model) showDetail(i int, convert convert936, edit readOnlyEdit) error {
	r := &m.rows[i]
	p := m.programs[r.file]
	body, err := p.DisplaySegment(r.card.Number, sourceDecoder(convert))
	if err == nil {
		if err = showText(m.detailHeader(i)+body, edit); err != nil {
			err = fmt.Errorf("文件 %02d  %s  段%02d（L%d–%d）  %w", r.file+1, p.Name(), r.card.Number, r.card.First, r.card.Last, err)
		}
	}
	r.detailErr = err
	if r.detailErr != nil {
		r.detailErr = fmt.Errorf("%w。\r\n无法完整显示详情，已阻止该段进入确认。", r.detailErr)
	}
	return r.detailErr
}

func (m *model) detail(i int) string {
	r := m.rows[i]
	return m.detailHeader(i) + m.programs[r.file].Original(r.card.Number)
}

func (m *model) detailHeader(i int) string {
	r := m.rows[i]
	c := r.card
	p := m.programs[r.file]
	s := c.Start
	var b strings.Builder
	fmt.Fprintf(&b, "%s\n%s    L%d – %d\n\n", m.files[r.file].path, p.Dialect(), c.First, c.Last)
	if c.Red() {
		b.WriteString("需逐项复核\n")
		for _, v := range c.Issues {
			b.WriteString("！" + v + "\n")
		}
	}
	if c.First == 1 {
		b.WriteString("\n从原程序头开始\n")
	} else {
		mode := s.Return
		if mode == "" {
			mode = "未知"
		}
		fmt.Fprintf(&b, "\n切点前状态\n%s %s %s %s %s %s\n固定循环返回方式 %s\n", s.Units, s.Work, s.Distance, s.Plane, s.FeedMode, s.Cycle, mode)
		fmt.Fprintf(&b, "T%d  %s H%s  %s D%s\nS%s %s F%s %s\n", s.Tool, s.Length, s.H, s.Radius, s.D, s.Speed, s.Spindle, s.Feed, s.Coolant)
	}
	b.WriteString("\n原始段落（只读）\n")
	return b.String()
}
