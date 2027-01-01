package nc

import (
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"
)

const Version = "v1.0.13"

type Selection struct {
	Program *Program
	Numbers []int // one-based; input order never reorders tools
}
type Options struct {
	Merge, OptionalStop, Renumber bool
	ProgramNumber                 int
}
type Output struct{ Name, Content string }
type Preview struct {
	dir      string
	outputs  []Output
	enc      map[string]string
	risky    bool
	review   string
	sources  []sourceRange
	selected []part
	audit    string
	used     bool
	attempt  uint64
}
type Ticket struct {
	plan      *Preview
	displayed string // UTF-8 text bound to this successful review
	attempt   uint64
}

func (p *Preview) Risky() bool       { return p.risky }
func (p *Preview) Outputs() []Output { return append([]Output(nil), p.outputs...) }
func (p *Preview) OutputEncoding(name string) string {
	if p == nil {
		return ""
	}
	return p.enc[name]
}
func (p *Preview) DisplayEncoding() string {
	if p == nil || len(p.enc) == 0 {
		return ""
	}
	encoding, first := "", true
	for _, value := range p.enc {
		if first {
			encoding, first = value, false
			continue
		}
		if value != encoding {
			return ""
		}
	}
	return encoding
}

// Review exposes raw bytes for library clients without a platform decoder.
// Once display verification starts, only ReviewForDisplay can authorize
// this plan. In particular the raw API cannot bypass a failed display.
func (p *Preview) Review() (string, Ticket) {
	if p.attempt != 0 || p.used || p.checkSources(checkRawLine) != nil {
		return p.review, Ticket{}
	}
	return p.review, Ticket{plan: p}
}

// Resolve the whole batch before any diagnostic can name a source.
// A retained card number may coincide with another input's auto number.
func numberSelections(inputs []Selection) ([]Selection, error) {
	result := make([]Selection, len(inputs))
	selected := make(map[*Program]bool)
	positions := make(map[int]int)
	for i, sel := range inputs {
		p := sel.Program
		if p == nil || len(sel.Numbers) == 0 {
			return nil, fmt.Errorf("每份输入须勾选至少一段")
		}
		if selected[p] {
			return nil, fmt.Errorf("同一程序请一次选完，按原序导出")
		}
		selected[p] = true
		if p.fileNumber == 0 {
			// Library callers may reuse an analysis in different batches.
			// Number only this plan, after checking the original identity.
			numbered := *p
			numbered.fileNumber = i + 1
			sel.Program = &numbered
		}
		n := sel.Program.fileNumber
		if first, ok := positions[n]; ok {
			return nil, fmt.Errorf("第 %d 份和第 %d 份输入的文件序号冲突，均为文件 %02d。请为每份来源指定不同的序号", first, i+1, n)
		}
		positions[n] = i + 1
		result[i] = sel
	}
	return result, nil
}

func Prepare(dir string, inputs []Selection, o Options) (*Preview, error) {
	if o.ProgramNumber < 1 || o.ProgramNumber > 9999 {
		return nil, fmt.Errorf("O 号须为 1–9999")
	}
	numbered, err := numberSelections(inputs)
	if err != nil {
		return nil, err
	}
	var all []part
	encoding := ""
	for _, sel := range numbered {
		p := sel.Program
		if p.structural != "" {
			return nil, fmt.Errorf("%s %s", p.sourceLabel(), p.structural)
		}
		if o.Merge {
			if len(all) > 0 && all[0].p.dialect != p.dialect {
				return nil, fmt.Errorf("不允许跨系统合并")
			}
			if encoding != "" && p.encoding != "" && encoding != p.encoding {
				return nil, fmt.Errorf("文件编码不一致，不能无损合并")
			}
			if p.encoding != "" {
				encoding = p.encoding
			}
		}
		chosen := make(map[int]bool)
		for _, n := range sel.Numbers {
			if n < 1 || n > len(p.segments) || chosen[n] {
				return nil, fmt.Errorf("段号重复或越界")
			}
			chosen[n] = true
		}
		for _, s := range p.segments {
			if !chosen[s.Number] {
				continue
			}
			if s.End.SafeZ == "" {
				return nil, fmt.Errorf("请先填写安全 Z 并复核单位及其对应的坐标系")
			}
			if o.Renumber {
				for i, l := range p.lines[s.First-1 : s.Last] {
					if l.Macro || l.Sub || l.Bad {
						return nil, fmt.Errorf("%s L%d 含宏、子程序或异常行，不允许重排行号", p.sourceLabel(), s.First+i)
					}
				}
			}
			all = append(all, part{p, s})
		}
	}
	if len(all) == 0 {
		return nil, fmt.Errorf("请先勾选段")
	}
	if !o.Merge && o.ProgramNumber+len(all)-1 > 9999 {
		return nil, fmt.Errorf("连续程序号超出 9999")
	}
	path, err := filepath.Abs(dir)
	if err != nil {
		return nil, err
	}
	info, err := os.Stat(path)
	if err != nil {
		return nil, err
	}
	if !info.IsDir() {
		return nil, fmt.Errorf("输出目录无效")
	}
	plan := &Preview{dir: path, enc: make(map[string]string), selected: all}
	var review reviewBuilder
	fmt.Fprintf(&review, "输出目录  %s\n请逐段核对安全高度、工件坐标、刀补与启动指令。写入前须确认。\n", path)
	for _, v := range all[1:] {
		if v.s.End.Units != all[0].s.End.Units {
			plan.risky = true
			review.WriteString("！所选段的单位不一致，请分别核对安全 Z。\n")
			break
		}
	}
	if o.Renumber {
		review.WriteString("已明确启用 N 行号重排（修改原行号）\n")
	}
	used := map[string]bool{}
	unique := func(base, ext string) (string, error) {
		for i := 1; ; i++ {
			name := base + ext
			if i > 1 {
				name = fmt.Sprintf("%s_%d%s", base, i, ext)
			}
			if used[strings.ToLower(name)] {
				continue
			}
			_, err := os.Lstat(filepath.Join(path, name))
			if os.IsNotExist(err) {
				used[strings.ToLower(name)] = true
				return name, nil
			}
			if err != nil {
				return "", err
			}
		}
	}
	for i, v := range all {
		if v.s.Red() {
			plan.risky = true
		}
		if o.Merge && i > 0 {
			continue
		}
		base := strings.TrimSuffix(v.p.name, filepath.Ext(v.p.name))
		parts := []part{v}
		suffix := fmt.Sprintf("_%02d_T%02d", v.s.Number, v.s.Tool)
		if v.s.Tool <= 0 {
			suffix = fmt.Sprintf("_%02d_刀号待定", v.s.Number)
		}
		if o.Merge {
			parts = all
			suffix = "_合并_01"
		}
		name, err := unique(base+suffix, ".nc")
		if err != nil {
			return nil, err
		}
		data, summary, err := compose(parts, o, o.ProgramNumber+i)
		if err != nil {
			return nil, err
		}
		fmt.Fprintf(&review, "\n──────── %s ────────\n%%\nO%04d\n", name, o.ProgramNumber+i)
		review.appendSummary(summary)
		review.WriteString("M30\n%\n")
		plan.outputs = append(plan.outputs, Output{name, data})
		plan.enc[name] = v.p.encoding
		if o.Merge {
			plan.enc[name] = encoding
		}
	}
	plan.audit, err = unique("刀序通_确认", ".json")
	if err != nil {
		return nil, err
	}
	fmt.Fprintf(&review, "\n确认记录  %s\n", plan.audit)
	plan.review, plan.sources = review.String(), review.sources
	return plan, nil
}

// Write never opens an existing file for writing. If a name was taken after
// preview, fail rather than silently changing the reviewed destination.
func (t Ticket) Write(confirm, acceptRisk bool) ([]string, error) {
	p := t.plan
	if p == nil || p.used || t.attempt != p.attempt || !confirm || len(p.outputs) == 0 {
		return nil, fmt.Errorf("须预览并确认，且不得重复提交")
	}
	if p.risky && !acceptRisk {
		return nil, fmt.Errorf("标红段未单独确认，已阻止导出")
	}
	p.used = true
	hashes := map[string]string{}
	for _, out := range p.outputs {
		hashes[out.Name] = fmt.Sprintf("%x", sha256.Sum256([]byte(out.Content)))
	}
	record := map[string]any{
		"version": Version, "approved_utc": time.Now().UTC(), "preview_confirmed": true, "risk_accepted": p.risky && acceptRisk,
		"review": p.review, "review_encoding": "UTF-8", "sha256": hashes,
	}
	text := t.displayed
	if text == "" {
		var err error
		text, err = p.renderReview(escapeSource)
		if err != nil {
			return nil, err
		}
	}
	if text != p.review {
		record["review"] = text
		record["review_encoding"] = "UTF-8，按界面显示（GBK 来源按 CP936 转换）。review_base64 保存完整预览原始字节"
		if t.displayed == "" {
			record["review_encoding"] = "UTF-8，GBK/CP936 来源含高位字节的行以 \\xHH 表示高位字节，反斜杠双写。review_base64 保存完整预览原始字节"
		}
		record["review_base64"] = []byte(p.review)
	}
	log, err := json.MarshalIndent(record, "", "  ")
	if err != nil {
		return nil, err
	}
	files := append([]Output{{p.audit, string(log)}}, p.outputs...)
	var paths []string
	for _, out := range files {
		target := filepath.Join(p.dir, out.Name)
		f, e := os.OpenFile(target, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0600)
		if e != nil {
			return paths, fmt.Errorf("未覆盖文件，已写 %d 项：%w", len(paths), e)
		}
		_, e = f.WriteString(out.Content)
		if e == nil {
			e = f.Sync()
		}
		closeErr := f.Close()
		if e == nil {
			e = closeErr
		}
		if e != nil {
			os.Remove(target)
			return paths, fmt.Errorf("写入失败，已写 %d 项：%w", len(paths), e)
		}
		paths = append(paths, target)
	}
	return paths, nil
}
