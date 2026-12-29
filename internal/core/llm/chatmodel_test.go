package llm

import "testing"

func TestResultTruncated(t *testing.T) {
	if !(Result{FinishReason: "length"}).Truncated() {
		t.Fatal("finish_reason=length 应判定为截断")
	}
	if (Result{FinishReason: "stop"}).Truncated() {
		t.Fatal("finish_reason=stop 不应判定为截断")
	}
}
