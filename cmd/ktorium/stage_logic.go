package main

import "ktorium/internal/stage"

type (
	stageBaseline  = stage.Baseline
	stageBeat      = stage.Beat
	stageEffect    = stage.Effect
	stageIssue     = stage.Issue
	stageMusic     = stage.Music
	stagePan       = stage.Pan
	stagePlacement = stage.Placement
	stageScenery   = stage.Scenery
	stageTarget    = stage.Target
)

func reduceStage(reply *coreReply, current int) stageTarget { return stage.Reduce(reply, current) }

func stageBeatAt(reply *coreReply, current int) stageBeat { return stage.BeatAt(reply, current) }
