package eino

import (
	"context"
	"errors"
	"fmt"

	"github.com/cloudwego/eino/components/model"
	einotool "github.com/cloudwego/eino/components/tool"
	"github.com/cloudwego/eino/compose"
	"github.com/cloudwego/eino/flow/agent"
	"github.com/cloudwego/eino/flow/agent/react"
	"github.com/cloudwego/eino/schema"
)

// ReActAgent is the small common execution primitive shared by the OnCall and
// Campus adapters. Domain prompts, evidence governance, and tool policies stay
// outside this interface.
type ReActAgent interface {
	Generate(context.Context, []*schema.Message, ...agent.AgentOption) (*schema.Message, error)
}

func NewReActAgent(
	ctx context.Context,
	chatModel model.ToolCallingChatModel,
	tools []einotool.BaseTool,
	maxGraphSteps int,
) (ReActAgent, error) {
	if chatModel == nil {
		return nil, errors.New("Eino ReAct ChatModel is required")
	}
	if maxGraphSteps <= 0 {
		return nil, errors.New("Eino ReAct max graph steps must be positive")
	}
	reactAgent, err := react.NewAgent(ctx, &react.AgentConfig{
		ToolCallingModel: chatModel,
		ToolsConfig: compose.ToolsNodeConfig{
			Tools: tools,
		},
		MaxStep: maxGraphSteps,
	})
	if err != nil {
		return nil, fmt.Errorf("build Eino ReAct Agent: %w", err)
	}
	return reactAgent, nil
}
