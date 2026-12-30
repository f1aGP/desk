package agent

import (
	"context"
	"encoding/json"
	"errors"
	"log"
	"strings"
	"sync"

	"github.com/cloudwego/eino/compose"
)

const pdfRounds = 4

// Only the compiled topology is shared. Each invocation owns its transcript,
// evidence and approval state. No graph node commits a database write.
type pdfRun struct {
	*pdfSession
	toolTranscript
	provider model
	round    int
	done     bool
}

var pdfGraph = sync.OnceValues(func() (compose.Runnable[*pdfRun, *pdfRun], error) {
	g := compose.NewGraph[*pdfRun, *pdfRun]()
	if err := errors.Join(
		g.AddLambdaNode("decide", compose.InvokableLambda(decidePDF)),
		g.AddLambdaNode("retrieve", compose.InvokableLambda(retrievePDF)),
		g.AddLambdaNode("annotate", compose.InvokableLambda(annotatePDF)),
		g.AddLambdaNode("verify", compose.InvokableLambda(verifyPDF)),
	); err != nil {
		return nil, err
	}
	if err := g.AddEdge(compose.START, "decide"); err != nil {
		return nil, err
	}
	if err := g.AddBranch("decide", compose.NewGraphBranch(routePDF, map[string]bool{"retrieve": true, "annotate": true, "verify": true})); err != nil {
		return nil, err
	}
	if err := g.AddEdge("retrieve", "decide"); err != nil {
		return nil, err
	}
	for _, name := range []string{"annotate", "verify"} {
		if err := g.AddBranch(name, compose.NewGraphBranch(func(_ context.Context, run *pdfRun) (string, error) {
			if run.done {
				return compose.END, nil
			}
			return "decide", nil
		}, map[string]bool{"decide": true, compose.END: true})); err != nil {
			return nil, err
		}
	}
	return g.Compile(context.Background(), compose.WithGraphName("PDFCoach"), compose.WithMaxRunSteps(2*pdfRounds+1))
})

func (r *Runtime) runPDF(ctx context.Context, s *pdfSession, messages []modelMessage) error {
	graph, err := pdfGraph()
	if err != nil {
		return err
	}
	if p, ok := r.provider.(*Provider); ok && p.StrictPDF() {
		s.strict = true
		messages[0].Content += strictPDFPrompt
	}
	run := &pdfRun{pdfSession: s, provider: r.provider, toolTranscript: newTranscript(messages)}
	_, err = graph.Invoke(ctx, run)
	return err
}

func decidePDF(ctx context.Context, run *pdfRun) (*pdfRun, error) {
	if run.round >= pdfRounds {
		return nil, ErrToolBudget
	}
	run.round++
	opts := run.options(run.round == pdfRounds)
	if opts.requireTool {
		// Replace the planning instructions only for this model request. Keep
		// the original tool messages and all verified evidence unchanged.
		base := run.messages[0].Content
		defer func() { run.messages[0].Content = base }()
		if run.wantsInk() {
			run.messages[0].Content += "\n取证已结束。现在只调用 annotate_pdf，按重要程度选取已读原文并完成本轮批注，不再读取。"
		} else {
			// Planning also covers plain-text replies with inline citations. Do
			// not mix that format into the structured delivery contract.
			run.messages[0].Content = answerDeliveryPrompt
			if run.used["attachments"] {
				run.messages[0].Content += attachmentPrompt
			}
			if run.reply.MemoryRef != nil {
				run.messages[0].Content += memoryPrompt
			}
		}
	}
	return run, run.complete(ctx, run.provider, opts)
}

func routePDF(_ context.Context, run *pdfRun) (string, error) {
	calls := run.answer.ToolCalls
	if len(calls) == 0 {
		return "verify", nil
	}
	switch calls[0].Function.Name {
	case "annotate_pdf":
		return "annotate", nil
	case "answer_pdf":
		return "verify", nil
	default:
		return "retrieve", nil
	}
}

func retrievePDF(ctx context.Context, run *pdfRun) (*pdfRun, error) {
	if run.round == pdfRounds {
		return nil, ErrToolBudget
	}
	results, err := run.retrieve(ctx, run.answer.ToolCalls)
	if err != nil {
		return nil, err
	}
	return run, run.replay(results)
}

func annotatePDF(_ context.Context, run *pdfRun) (*pdfRun, error) {
	results, err := run.annotate(run.answer.ToolCalls, run.round == pdfRounds)
	if err != nil {
		return nil, err
	}
	if results != nil {
		return run, run.replay(results)
	}
	run.done = true
	return run, nil
}

func verifyPDF(_ context.Context, run *pdfRun) (*pdfRun, error) {
	text := strings.TrimSpace(run.answer.Content)
	if calls := run.answer.ToolCalls; len(calls) > 0 {
		if len(calls) != 1 || !run.mayAnswer() {
			return nil, ErrInvalidTool
		}
		var err error
		text, err = run.structuredAnswer(calls[0].Function.Arguments)
		if err != nil {
			if run.round == pdfRounds || run.repaired {
				return nil, err
			}
			run.repaired = true
			run.record("重新核对讲解出处")
			var issue citationIssue
			if !errors.As(err, &issue) {
				return nil, err
			}
			log.Printf("PDF coach: answer_pdf repair: %s", issue)
			feedback, _ := json.Marshal(map[string]string{"message": "请重新调用 answer_pdf。" + issue.Error()})
			return run, run.replay([]string{string(feedback)})
		}
		run.record("整理讲解与出处")
	} else if run.round < pdfRounds {
		if feedback := run.review(text); feedback != "" {
			run.messages = append(run.messages, run.answer, modelMessage{Role: "system", Content: feedback})
			return run, nil
		}
	}
	if (run.wantsInk() || run.access.writable) && len(run.lines) > 0 {
		return nil, ErrInkNoTool
	}
	run.done = true
	return run, run.explain(text)
}
