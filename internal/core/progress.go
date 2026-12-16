package core

import "context"

// Progress describes an execution phase. Total zero updates the stage name
// within the current phase.
type Progress struct {
	Stage            string
	Completed, Total int
}

type progressKey struct{}

func WithProgress(ctx context.Context, report func(Progress)) context.Context {
	return context.WithValue(ctx, progressKey{}, report)
}

func ReportProgress(ctx context.Context, progress Progress) {
	if report, _ := ctx.Value(progressKey{}).(func(Progress)); report != nil {
		report(progress)
	}
}
