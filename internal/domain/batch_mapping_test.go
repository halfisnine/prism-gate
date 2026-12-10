package domain

import "testing"

func TestReplaceModelTextLiteralAnywhereAllMatches(t *testing.T) {
	for _, x := range [][4]string{{"[测试]gemini", "[测试]", "[白玉盘-次]", "[白玉盘-次]gemini"}, {"mid-preview-pro", "preview", "standard", "mid-standard-pro"}, {"v1-model-v1", "v1", "$&", "$&-model-$&"}, {"A-old-old", "old", "", "A--"}, {"Model", "model", "x", "Model"}} {
		got, _, e := ReplaceModelText(x[0], x[1], x[2])
		if e != nil || got != x[3] {
			t.Fatal(x, got, e)
		}
	}
	if _, _, e := ReplaceModelText("model", "", "x"); e == nil {
		t.Fatal("empty find accepted")
	}
}
