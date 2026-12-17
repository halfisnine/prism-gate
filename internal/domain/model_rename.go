package domain

type ModelRename struct {
	ModelID    string `json:"model_id"`
	PublicName string `json:"public_name"`
}
type BatchRenameRequest struct {
	DraftRevision DraftRevision `json:"draft_revision"`
	Items         []ModelRename `json:"items"`
}
