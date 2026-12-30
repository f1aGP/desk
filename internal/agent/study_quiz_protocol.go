package agent

import (
	"context"
	"encoding/json"
	"errors"
)

// These are output schemas only. The model gets no book, memory or writing
// tools during either stage. Other providers keep the plain JSON protocol.
var quizSetTool = pdfTool("submit_quiz", "提交一组单选题。若无法出题，填写原因状态并返回空数组。", `{
	"type":"object","properties":{
		"status":{"type":"string","enum":["OK","INSUFFICIENT","CONFLICT"]},
		"questions":{"type":"array","items":{"type":"object","properties":{
			"question":{"type":"string"},
			"choices":{"type":"array","items":{"type":"string"}},
			"correct":{"type":"integer","minimum":1,"maximum":3},
			"basis":{"type":"string"},
			"source_ids":{"type":"array","items":{"type":"integer","minimum":1}},
			"explanation":{"type":"string"}
		}}}
	}}`)

var quizKeysTool = pdfTool("submit_answers", "逐题独立核对 A、B、C 三项，yes 表示符合要求，no 表示不符，unclear 表示存疑。", `{
	"type":"object","properties":{
		"answers":{"type":"array","items":{"type":"object","properties":{
			"result":{"type":"string","description":"根据题设独立算得的简短结果或判断标准，不填选项编号，限40字"},
			"a":{"type":"string","enum":["yes","no","unclear"]},
			"b":{"type":"string","enum":["yes","no","unclear"]},
			"c":{"type":"string","enum":["yes","no","unclear"]}
		}}}
	}}`)

// The reviewer must rule out both distractors, not just pick a favorite.
func reviewedKeys(raw json.RawMessage) (string, error) {
	var checks []struct{ A, B, C string }
	if json.Unmarshal(raw, &checks) != nil || len(checks) == 0 {
		return "", ErrQuizReview
	}
	keys := make([]int, len(checks))
	for i, check := range checks {
		matches, certain := 0, true
		for j, verdict := range []string{check.A, check.B, check.C} {
			switch verdict {
			case "yes":
				matches++
				keys[i] = j + 1
			case "no":
			case "unclear":
				certain = false
			default:
				return "", ErrQuizReview
			}
		}
		if !certain || matches != 1 {
			keys[i] = 0
		}
	}
	data, err := json.Marshal(keys)
	return string(data), err
}

func (r *Runtime) quizCompletion(ctx context.Context, prompt string, input any, count int, review bool) (string, error) {
	limit := 3000
	if count == 0 {
		limit = 1400
	}
	if review {
		limit = 480
	}
	p, ok := r.provider.(*Provider)
	if !ok || !p.StrictPDF() || count == 0 {
		if review && count != 0 {
			prompt += "只返回 JSON 数字数组，每题按 choices 中的位置填 1、2 或 3，整题存疑填 0。"
		}
		return r.studyCompletion(ctx, prompt, input, limit)
	}
	name, tool, invalid := "submit_quiz", quizSetTool, ErrQuizFormat
	promptSuffix := "把上述数组放入 questions，正常时 status 填 OK，材料不足或冲突时把对应状态放入 status，questions 留空。"
	if review {
		name, tool, invalid = "submit_answers", quizKeysTool, ErrQuizReview
		promptSuffix = "按题序填写 answers，每题先在 result 写出题目所求的具体结果或判断标准，再逐一对照 choices 的三项填写 a、b、c。若问错误或不可能的选项，只有错误或不可能的选项符合题干要求。符合题干要求填 yes，不符合填 no，不能确定填 unclear。整题存疑时三项均填 unclear。"
	}
	payload, err := json.Marshal(input)
	if err != nil {
		return "", err
	}
	msg, err := r.provider.Complete(ctx, []modelMessage{
		{Role: "system", Content: prompt + "\n只调用一次 " + name + " 提交结果。" + promptSuffix},
		{Role: "user", Content: string(payload)},
	}, completionOptions{tools: []json.RawMessage{tool}, maxTokens: limit, strict: true, requireTool: true})
	if err != nil {
		return "", errors.Join(ErrTurnFailed, err)
	}
	if len(msg.ToolCalls) != 1 || msg.ToolCalls[0].Function.Name != name {
		return "", invalid
	}
	var out struct {
		Status             string
		Questions, Answers json.RawMessage
	}
	if json.Unmarshal([]byte(msg.ToolCalls[0].Function.Arguments), &out) != nil {
		return "", invalid
	}
	if review {
		return reviewedKeys(out.Answers)
	}
	switch out.Status {
	case "OK":
		return string(out.Questions), nil
	case "CONFLICT", "INSUFFICIENT":
		return out.Status, nil
	default:
		return "", invalid
	}
}
