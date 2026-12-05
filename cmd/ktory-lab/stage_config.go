package main

import (
	"bytes"
	"encoding/json"
	"fmt"
	"math"
	"slices"
	"strconv"
	"strings"
)

// The stage vocabulary is independent of the renderer and the file watcher.
type stageBinding struct {
	Effect string            `json:"effect"`
	Params []string          `json:"params"`
	Names  map[string]string `json:"names,omitempty"`
}

type stageConfig struct {
	Aspect  string                   `json:"aspect"`
	Folders map[string][]string      `json:"folders"`
	Tags    map[string]*stageBinding `json:"tags"`
}

var stageParameters = map[string][]string{
	"background": {"id", "seconds"}, "portrait": {"id", "side"},
	"playMusic": {"track", "volume", "loop"}, "musicVolume": {"volume", "seconds"},
	"pauseMusic": {}, "stopMusic": {"seconds"}, "playSound": {"id", "volume"},
	"shake": {"strength", "seconds"}, "flash": {"seconds"},
}

func defaultStageConfig() stageConfig {
	cfg := stageConfig{Aspect: "16:9", Folders: map[string][]string{
		"background": {"backgrounds"}, "portrait": {"portraits"}, "music": {"audio", "bgm"}, "sound": {"audio", "se"},
	}, Tags: map[string]*stageBinding{}}
	for tag, effect := range map[string]string{
		"bg": "background", "background": "background", "portrait": "portrait",
		"playbgm": "playMusic", "setbgmvolume": "musicVolume", "pausebgm": "pauseMusic",
		"stopbgm": "stopMusic", "playse": "playSound", "se": "playSound", "shake": "shake", "flash": "flash",
	} {
		cfg.Tags[tag] = &stageBinding{Effect: effect, Params: slices.Clone(stageParameters[effect])}
	}
	return cfg
}

func stageAspect(s string) (float32, bool) {
	left, right, ok := strings.Cut(s, ":")
	w, e1 := strconv.ParseFloat(strings.TrimSpace(left), 32)
	h, e2 := strconv.ParseFloat(strings.TrimSpace(right), 32)
	r := float32(w / h)
	return r, ok && e1 == nil && e2 == nil && w > 0 && h > 0 && r > 0 && !math.IsInf(float64(r), 0)
}

// Keep byte offsets for field errors, including errors inside a tag override.
type stageField struct {
	raw    json.RawMessage
	offset int
}
type stageConfigError struct {
	offset  int
	message string
}

func (e stageConfigError) Error() string          { return e.message }
func (v stageField) invalid(message string) error { return stageConfigError{v.offset, message} }

func (v stageField) fields(visit func(string, stageField) error) error {
	d := json.NewDecoder(bytes.NewReader(v.raw))
	if t, _ := d.Token(); t != json.Delim('{') {
		return v.invalid("需要 JSON 对象")
	}
	for d.More() {
		k, _ := d.Token()
		var raw json.RawMessage
		if err := d.Decode(&raw); err != nil {
			return err
		}
		child := stageField{raw, v.offset + int(d.InputOffset()) - len(raw)}
		if err := visit(k.(string), child); err != nil {
			if e, ok := err.(stageConfigError); ok {
				e.message = k.(string) + "：" + e.message
				return e
			}
			return err
		}
	}
	return nil
}

func (v stageField) stringValue() (string, error) {
	var s string
	if len(v.raw) == 0 || v.raw[0] != '"' || json.Unmarshal(v.raw, &s) != nil {
		return "", v.invalid("需要字符串")
	}
	return s, nil
}

func (v stageField) strings() ([]string, error) {
	d := json.NewDecoder(bytes.NewReader(v.raw))
	if token, _ := d.Token(); token != json.Delim('[') {
		return nil, v.invalid("需要字符串数组")
	}
	out := []string{}
	for d.More() {
		var raw json.RawMessage
		if err := d.Decode(&raw); err != nil {
			return nil, err
		}
		field := stageField{raw, v.offset + int(d.InputOffset()) - len(raw)}
		value, err := field.stringValue()
		if err != nil {
			return nil, err
		}
		out = append(out, value)
	}
	return out, nil
}

func parseStageBinding(v stageField, original *stageBinding) (*stageBinding, error) {
	if string(v.raw) == "null" {
		return nil, nil
	}
	b := new(stageBinding)
	if original != nil {
		b.Effect = original.Effect
	}
	err := v.fields(func(key string, f stageField) (err error) {
		switch key {
		case "effect":
			b.Effect, err = f.stringValue()
		case "params":
			b.Params, err = f.strings()
		case "names":
			b.Names = map[string]string{}
			err = f.fields(func(alias string, target stageField) error {
				name, err := target.stringValue()
				b.Names[strings.ToLower(alias)] = strings.ToLower(name)
				return err
			})
		}
		return err
	})
	if err != nil {
		return nil, err
	}
	params, ok := stageParameters[b.Effect]
	if !ok {
		return nil, v.invalid(fmt.Sprintf("未知效果 %q", b.Effect))
	}
	if b.Params == nil {
		b.Params = slices.Clone(params)
	}
	for i, p := range b.Params {
		b.Params[i] = strings.ToLower(p)
		if slices.Contains(b.Params[:i], b.Params[i]) {
			return nil, v.invalid("位置参数重复：" + p)
		}
		if !slices.Contains(params, b.Params[i]) {
			return nil, v.invalid("未知效果参数 " + p)
		}
	}
	for _, p := range b.Names {
		if !slices.Contains(params, p) {
			return nil, v.invalid("未知效果参数 " + p)
		}
	}
	return b, nil
}

func parseStageConfig(data []byte) (stageConfig, error) {
	cfg := defaultStageConfig()
	var root json.RawMessage
	err := json.Unmarshal(data, &root)
	if err == nil {
		v := stageField{root, bytes.Index(data, root)}
		err = v.fields(func(key string, f stageField) error {
			switch key {
			case "aspect":
				s, e := f.stringValue()
				if e != nil {
					return e
				}
				if _, ok := stageAspect(s); !ok {
					return f.invalid("画面比例应写成 16:9 或 4:3 等正数比例")
				}
				cfg.Aspect = s
			case "folders":
				return f.fields(func(kind string, v stageField) error {
					dirs, e := v.strings()
					cfg.Folders[kind] = dirs
					return e
				})
			case "tags":
				return f.fields(func(name string, v stageField) error {
					b, e := parseStageBinding(v, cfg.Tags[strings.ToLower(name)])
					cfg.Tags[strings.ToLower(name)] = b
					return e
				})
			}
			return nil
		})
	}
	if err != nil {
		offset := 0
		switch e := err.(type) {
		case *json.SyntaxError:
			offset = int(e.Offset) - 1
		case stageConfigError:
			offset = e.offset
		}
		line := 1 + bytes.Count(data[:min(len(data), max(0, offset))], []byte("\n"))
		return defaultStageConfig(), fmt.Errorf("舞台配置有误：%v（第 %d 行）", err, line)
	}
	return cfg, nil
}
