package nc

import (
	"bytes"
	_ "embed"
	"encoding/json"
	"fmt"
	"io"
	"slices"
	"strings"
)

//go:embed dialects.json
var defaults []byte

type Dialect string

const (
	Fanuc      Dialect = "fanuc"
	Mitsubishi Dialect = "mitsubishi"
	Unknown    Dialect = ""
)

type profile struct {
	Features []string `json:"features"`
	Rigid    []string `json:"rigid"`
	Head     []string `json:"head"`
	Resume   []string `json:"resume"`
	Tail     []string `json:"tail"`

	otherRigid []string // normalized codes for warnings only, never for detection
}
type Config struct{ profiles map[Dialect]profile }

func DefaultConfig() Config {
	c, err := LoadConfig(defaults)
	if err != nil {
		panic(err)
	}
	return c
}
func LoadConfig(raw []byte) (Config, error) {
	var c Config
	dec := json.NewDecoder(bytes.NewReader(raw))
	dec.DisallowUnknownFields()
	if err := dec.Decode(&c.profiles); err != nil {
		return c, err
	}
	if dec.Decode(new(any)) != io.EOF || len(c.profiles) != 2 {
		return c, fmt.Errorf("配置须为双系统 JSON")
	}
	for _, id := range []Dialect{Fanuc, Mitsubishi} {
		p := c.profiles[id]
		if len(p.Features) == 0 || len(p.Rigid) == 0 {
			return c, fmt.Errorf("%s 缺少识别表", id)
		}
		for _, table := range [][]string{p.Features, p.Rigid} {
			for i, t := range table {
				l := Parse([]byte(t))
				if len(l) != 1 || l[0].Bad || len(l[0].Words) != 1 || !l[0].any("GM") || l[0].Words[0].Start != 0 || l[0].Words[0].End != len(t) {
					return c, fmt.Errorf("非法特征 %s", t)
				}
				table[i] = l[0].Words[0].code()
			}
		}
		// Only permit rearranging approved words within a stage. Arbitrary
		// executable text could silently insert an axis move or a speed.
		if !templateOK(p.Head, "{units} {plane} G90 {feedMode} {work} {return} G40 G49 G80 {distance} {preselect}") ||
			!templateOK(p.Resume, "{speed} {spindle} {length} {coolant} {feed} {motion}") ||
			!templateOK(p.Tail, "G80 G40 G90 G00 Z{safeZ} G49 M09 M05") {
			return c, fmt.Errorf("%s 模板缺项或有非许可指令", id)
		}
		flat := strings.Fields(strings.Join(p.Tail, " "))
		resume := strings.Fields(strings.Join(p.Resume, " "))
		if !slices.Contains(flat[:2], "G80") || !slices.Contains(flat[:2], "G40") ||
			!slices.Equal(flat[2:6], []string{"G90", "G00", "Z{safeZ}", "G49"}) ||
			!hasString(p.Tail, "G90 G00 Z{safeZ}") {
			return c, fmt.Errorf("%s 安全尾顺序错误，须先用 G80 和 G40 取消固定循环及半径补偿，再单行 G90 G00 Z{safeZ} 回退，之后 G49 并关闭冷却和主轴", id)
		}
		if len(p.Head) < 2 || !slices.Equal(p.Head[len(p.Head)-2:], []string{"{distance}", "{preselect}"}) ||
			slices.Index(resume, "{speed}") > slices.Index(resume, "{spindle}") {
			return c, fmt.Errorf("%s 模板顺序错误", id)
		}
	}
	// A manual choice resolves detection, but the other controller's
	// rigid codes still require review, even for an otherwise ordinary G/M.
	fanuc, mitsubishi := c.profiles[Fanuc], c.profiles[Mitsubishi]
	fanuc.otherRigid = mitsubishi.Rigid
	mitsubishi.otherRigid = fanuc.Rigid
	c.profiles[Fanuc], c.profiles[Mitsubishi] = fanuc, mitsubishi
	return c, nil
}
func templateOK(lines []string, allowed string) bool {
	words := map[string]int{}
	for _, t := range strings.Fields(allowed) {
		words[t]++
	}
	for _, l := range lines {
		if l == "" || strings.Join(strings.Fields(l), " ") != l {
			return false
		}
		for _, t := range strings.Fields(l) {
			words[t]--
		}
	}
	for _, n := range words {
		if n != 0 {
			return false
		}
	}
	return true
}
func hasString(a []string, v string) bool {
	for _, s := range a {
		if s == v {
			return true
		}
	}
	return false
}
func (c Config) detect(lines []Line) Dialect {
	var found Dialect
	certain := false
	for _, l := range lines {
		// A parsed feature on a macro or optional block can contradict a
		// choice, but cannot prove that choice by itself.
		for _, w := range l.Words {
			if w.Letter != 'G' && w.Letter != 'M' {
				continue
			}
			for d, p := range c.profiles {
				if hasString(p.Features, w.code()) {
					if found != "" && found != d {
						return Unknown
					}
					found = d
					certain = certain || (!l.conditional && !l.Macro && !l.Bad)
				}
			}
		}
	}
	if !certain {
		return Unknown
	}
	return found
}
func (c Config) Detect(data []byte) Dialect { return c.detect(Parse(data)) }
func render(lines []string, values map[string]string) []string {
	var out []string
	for _, s := range lines {
		var parts []string
		for _, t := range strings.Fields(s) {
			if v, ok := values[t]; ok {
				t = v
			}
			if t != "" {
				parts = append(parts, t)
			}
		}
		if len(parts) > 0 {
			out = append(out, strings.Join(parts, " "))
		}
	}
	return out
}
