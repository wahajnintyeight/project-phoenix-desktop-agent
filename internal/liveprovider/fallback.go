package liveprovider

import (
	"context"
	"errors"

	"phoenix/internal/action"
	"phoenix/internal/provider"
)

// compatSession is the screenshot loop over an OpenAI-compatible HTTP API.
type compatSession struct {
	o      Options
	client provider.Provider
}

func newCompat(id provider.ID, o Options) (Session, error) {
	spec, ok := provider.SpecFor(id)
	if !ok {
		return nil, errors.New("this provider has no live engine")
	}
	if o.Settings.APIKey == "" {
		return nil, errors.New("save an API key for " + spec.Name + " in Settings first")
	}
	if o.Settings.Model == "" {
		return nil, errors.New("choose a model for " + spec.Name + " in Settings first")
	}
	return &compatSession{o: o, client: provider.OpenAICompat{Spec: spec}}, nil
}

func (c *compatSession) Fresh() bool { return true }
func (c *compatSession) Reset()      {}
func (c *compatSession) Close() error {
	return nil
}

func (c *compatSession) Turn(ctx context.Context, t Turn, calls chan<- Call) (Usage, error) {
	req := provider.Request{Prompt: t.Text, System: c.o.System, MaxOutputTokens: 1500}
	usage := Usage{BytesSent: len(t.Text) + len(c.o.System)}
	for _, img := range t.Images {
		req.Images = append(req.Images, provider.ToolImage{MIMEType: "image/jpeg", Data: img.JPEG})
		usage.BytesSent += len(img.JPEG) * 4 / 3
	}
	var parser action.Stream
	var failure string
	result, err := c.client.Run(ctx, c.o.Settings, req, func(ev provider.Event) {
		switch ev.Kind {
		case provider.EvTextDelta, provider.EvText:
			emit(ctx, &parser, ev.Text, calls)
		case provider.EvError:
			failure = ev.Text
		}
	})
	u := result.Usage
	usage.InputTokens, usage.OutputTokens, usage.CachedTokens, usage.CostUSD = u.InputTokens, u.OutputTokens, u.CachedTokens, u.CostUSD
	usage.Reported = u.InputReported || u.OutputReported
	if err == nil && result.IsError {
		if failure == "" {
			failure = result.Text
		}
		err = errors.New(firstLine(failure))
	}
	return usage, err
}
