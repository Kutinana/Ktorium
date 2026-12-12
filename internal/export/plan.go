package webexport

import (
	"context"
	"strings"
)

type ExportPlan struct {
	Files, AssetCount int
	EstimatedBytes    int64
	HasCustomCSS      bool
	SpeakerFont       bool
	ContentFont       bool
	Warnings          []Diagnostic
}

// Plan estimates the bundle using the same rules as Write, without creating files.
func Plan(ctx context.Context, opts Options) (ExportPlan, error) {
	root, err := openSource(opts.Root)
	if err != nil {
		return ExportPlan{}, err
	}
	if root != nil {
		defer root.Close()
	}
	opts.Progress = nil
	result, definition, err := build(ctx, opts, root, nil)
	if err != nil {
		return ExportPlan{}, err
	}
	assets := len(definition.AssetIndex)
	if definition.CoverImage != "" && !strings.HasPrefix(definition.CoverImage, "assets/") {
		assets++ // A cover selected outside the project is written at the bundle root.
	}
	return ExportPlan{
		Files: result.Files, AssetCount: assets, EstimatedBytes: result.Bytes,
		HasCustomCSS: definition.CustomCSS, SpeakerFont: definition.Fonts["speaker"].Path != "",
		ContentFont: definition.Fonts["content"].Path != "",
		Warnings:    result.Warnings,
	}, ctx.Err()
}
