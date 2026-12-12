package domain

import "testing"

func TestReplaceModelTextLiteralAnywhereAllMatches(t *testing.T) {
	for _, x := range [][4]string{{"[测试]gemini", "[测试]", "[白玉盘-次]", "[白玉盘-次]gemini"}, {"mid-preview-pro", "preview", "standard", "mid-standard-pro"}, {"v1-model-v1", "v1", "$&", "$&-model-$&"}, {"A-old-old", "old", "", "A--"}, {"Model", "model", "x", "Model"}} {
		got, _, e := ReplaceModelText(x[0], x[1], x[2])
		if e != nil || got != x[3] {
			t.Fatal(x, got, e)
		}
	}
	if name, count, e := ReplaceModelText("model", "", "x"); e != nil || name != "model" || count != 0 {
		t.Fatal("optional replacement must preserve original name", name, count, e)
	}
}

func TestBatchCandidateAndSelectedLimits(t *testing.T) {
	mapping := MappingBatchRequest{}
	formal := FormalBatchRequest{}
	for i := 0; i < 201; i++ {
		mapping.Rows = append(mapping.Rows, MappingRow{Action: "create"})
		formal.Rows = append(formal.Rows, FormalBatchRow{})
	}
	if mapping.ValidateBatchSize() == nil || formal.ValidateBatchSize() == nil {
		t.Fatal("selected rows above limit accepted")
	}
	mapping.Rows[200].Action = "skip"
	excluded := false
	formal.Rows[200].Selected = &excluded
	if mapping.ValidateBatchSize() != nil || formal.ValidateBatchSize() != nil {
		t.Fatal("excluded row consumed operation limit")
	}
}
