package agent

import (
	"context"
	"strings"
	"unicode/utf8"

	"desk/internal/domain"
	"desk/internal/memory"
)

func (r *Runtime) SavePreferences(ctx context.Context, subject string, p memory.Preferences) error {
	p.Instruction = strings.TrimSpace(p.Instruction)
	if skills[p.Skill] == "" || utf8.RuneCountInString(p.Instruction) > 600 {
		return domain.InvalidInput("请选择有效 Skill，自定义偏好最多 600 字")
	}
	return r.memory.SavePreferences(ctx, subject, p)
}

var skills = map[string]string{
	"coach":    "讲解：先定位卡点，用一个贴近当前科目的小例子解释，再给一道可立刻自测的问题。",
	"practice": "练习：一次只出一道题。先等作答，再根据步骤反馈；不要先揭晓答案，除非学生明确要求。",
	"planner":  "规划：先确认学习目标、可用时间和截止日；把任务拆成有可验证产出的步骤。有明确日期和任务时用工具提出预约。",
}
