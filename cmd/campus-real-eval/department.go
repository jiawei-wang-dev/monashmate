package main

import (
	"strings"
	"time"

	graph "github.com/jiawei-wang-dev/WatchOps-Lite/internal/campus/graph"
	"github.com/jiawei-wang-dev/WatchOps-Lite/internal/campus/learning"
)

// Evaluate what department LLMs actually wrote, with their validated sources,
// against the same reviewed expected facts. Global synthesis cannot mask an
// empty, incorrect or uncited department answer.
func evaluateDepartmentAnswers(item learning.ReplayCase, output graph.CampusFinalResult, elapsed time.Duration) learning.ReplayResult {
	if item.Expectations.Outcome != graph.OutcomeAnswered {
		return learning.EvaluateReplay(item, output, elapsed)
	}
	answer := output
	answer.Answer = ""
	answer.Citations = nil
	texts := []string{}
	for _, summary := range output.Trace.DepartmentSummaries {
		texts = append(texts, summary.Summary)
		answer.Citations = append(answer.Citations, summary.Sources...)
	}
	answer.Answer = strings.Join(texts, "\n")
	return learning.EvaluateReplay(item, answer, elapsed)
}
