// Package share reads and writes offline dsh-go conversation files. The replay
// model has no engine/session handles, command callbacks, URLs or local paths.
package share

type Draft struct {
	Title    string  `json:"title"`
	Start    string  `json:"start"`
	Thinking bool    `json:"thinking"`
	Tools    bool    `json:"tools"`
	Entries  []Entry `json:"entries"`
}

type Replay struct {
	V        int              `json:"v"`
	Schema   int              `json:"schema"`
	Title    string           `json:"title"`
	Start    string           `json:"start"`
	Model    string           `json:"model,omitempty"`
	App      string           `json:"app,omitempty"`
	Created  string           `json:"created,omitempty"`
	Range    *Range           `json:"range,omitempty"`
	Thinking bool             `json:"thinking"`
	Tools    bool             `json:"tools"`
	Entries  []Entry          `json:"entries"`
	Assets   map[string]Asset `json:"assets"`
}

type Range struct {
	From int64 `json:"from"`
	To   int64 `json:"to"`
	Of   int64 `json:"of"`
}

type Entry struct {
	Type    string     `json:"type"`
	T       int64      `json:"t"`
	D       *int64     `json:"d,omitempty"`
	End     string     `json:"end,omitempty"`
	Steps   *int64     `json:"steps,omitempty"`
	Tokens  *int64     `json:"tokens,omitempty"`
	Text    string     `json:"text,omitempty"`
	Source  string     `json:"source,omitempty"`
	Images  []ImageRef `json:"images,omitempty"`
	Files   []FileRef  `json:"files,omitempty"`
	Think   string     `json:"think,omitempty"`
	Plain   string     `json:"plain,omitempty"`
	Model   string     `json:"model,omitempty"`
	Cut     bool       `json:"cut,omitempty"`
	Name    string     `json:"name,omitempty"`
	Summary string     `json:"summary,omitempty"`
	Verb    string     `json:"verb,omitempty"`
	Status  string     `json:"status,omitempty"`
	Result  string     `json:"result,omitempty"`
	More    int64      `json:"more,omitempty"`
	Error   string     `json:"error,omitempty"`
	Args    string     `json:"args,omitempty"` // Display text only.
	Kind    string     `json:"kind,omitempty"`
	Items   []Todo     `json:"items,omitempty"`
	Phase   string     `json:"phase,omitempty"`
	Line    string     `json:"line,omitempty"`
	OK      *bool      `json:"ok,omitempty"`
}

type ImageRef struct {
	ID   string `json:"id"`
	Name string `json:"name,omitempty"`
	W    *int64 `json:"w,omitempty"`
	H    *int64 `json:"h,omitempty"`
}

type FileRef struct {
	Name string `json:"name"`
	Size *int64 `json:"size,omitempty"`
}

type Todo struct {
	Text   string `json:"text"`
	Status string `json:"status"`
}

type Asset struct {
	Type string `json:"type"`
	Data string `json:"data"`
	W    *int64 `json:"w,omitempty"`
	H    *int64 `json:"h,omitempty"`
}
