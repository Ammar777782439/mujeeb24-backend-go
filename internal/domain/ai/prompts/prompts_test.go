package prompts

import (
	"strings"
	"testing"
)

func TestCustomerSalesPromptsTreatCurrentMessageAsAuthoritativeRequest(t *testing.T) {
	for _, tc := range []struct {
		name   string
		prompt string
	}{
		{name: "customer_sales", prompt: CustomerSalesSystemPrompt},
		{name: "batch_evaluation", prompt: BatchEvaluationSystemPrompt},
		{name: "final_evaluation", prompt: FinalEvaluationSystemPrompt},
	} {
		t.Run(tc.name, func(t *testing.T) {
			for _, required := range []string{
				"الرسالة الحالية",
				"المراجع السابقة",
				"لا توجد كلمة منفردة",
				"لا تخمّن المنتج",
			} {
				if !strings.Contains(tc.prompt, required) {
					t.Errorf("prompt is missing contextual-reference rule %q", required)
				}
			}
		})
	}

	if CustomerSalesSystemPromptVersion != "customer-sales-v16-contextual-reference" {
		t.Fatalf("unexpected Customer Sales prompt version: %s", CustomerSalesSystemPromptVersion)
	}
	if BatchEvaluationSystemPromptVersion != "batch-evaluation-v3-contextual-reference" {
		t.Fatalf("unexpected Batch Evaluation prompt version: %s", BatchEvaluationSystemPromptVersion)
	}
	if FinalEvaluationSystemPromptVersion != "final-evaluation-v6-contextual-reference" {
		t.Fatalf("unexpected Final Evaluation prompt version: %s", FinalEvaluationSystemPromptVersion)
	}
}
