package domain

// API models are separate from the prototype's in-memory Config. Decimal prices,
// credential references and entity revisions are added with their real features.
type BusinessConfig struct {
	Channels []any    `json:"channels"`
	Keys     []any    `json:"keys"`
	Models   []any    `json:"models"`
	Prices   []any    `json:"prices"`
	Settings Settings `json:"settings"`
}
type Settings struct {
	AttemptPolicy struct {
		Mode        string `json:"mode"`
		MaxAttempts int    `json:"max_attempts"`
	} `json:"attempt_policy"`
	Timeouts struct {
		Connect int `json:"connect_seconds"`
		First   int `json:"first_response_seconds"`
		Idle    int `json:"stream_idle_seconds"`
		Total   int `json:"total_seconds"`
	} `json:"timeouts"`
}

func EmptyConfig() BusinessConfig {
	c := BusinessConfig{Channels: []any{}, Keys: []any{}, Models: []any{}, Prices: []any{}}
	c.Settings.AttemptPolicy.Mode = "limited"
	c.Settings.AttemptPolicy.MaxAttempts = 3
	c.Settings.Timeouts.Connect = 5
	c.Settings.Timeouts.First = 180
	c.Settings.Timeouts.Idle = 120
	c.Settings.Timeouts.Total = 900
	return c
}

type Draft struct {
	Revision      int64          `json:"revision"`
	BaseVersionID int64          `json:"base_version_id"`
	Config        BusinessConfig `json:"config"`
}
type Release struct {
	ID        int64  `json:"id"`
	CreatedAt string `json:"created_at"`
	Note      string `json:"note"`
}

type ReleasePage struct {
	Items      []Release `json:"items"`
	NextCursor *string   `json:"next_cursor"`
}
