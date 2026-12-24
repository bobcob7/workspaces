package mailapi

// ReportRequest is Mail.Report: a note ws writes for the person about a
// workspace (notifications design §7). Type is what happened; ItemLoopBlocked is the only one
// so far. A report is the caller's: the service writes its From and To.
type ReportRequest struct {
	Caller Caller `json:"caller"`
	Type   string `json:"type"`
	Title  string `json:"title,omitempty"`
	Body   string `json:"body,omitempty"`
	Loop   string `json:"loop,omitempty"`
}
