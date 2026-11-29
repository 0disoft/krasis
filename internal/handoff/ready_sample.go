package handoff

import "context"

type ReadyStage uint8

const (
	ReadyWTS ReadyStage = iota
	ReadyReleasePreInstall
)

type readySamplerKey struct{}
type ReadySampler func(context.Context, ReadyStage, func(string))

func WithReadySampler(ctx context.Context, sample ReadySampler) context.Context {
	return context.WithValue(ctx, readySamplerKey{}, sample)
}

func SampleReady(ctx context.Context, stage ReadyStage, emitETW func(string)) {
	if sample, _ := ctx.Value(readySamplerKey{}).(ReadySampler); sample != nil {
		sample(ctx, stage, emitETW)
	}
}
