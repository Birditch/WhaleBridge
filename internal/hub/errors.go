package hub

// hubError is a refusal with the status and code the API reports.
type hubError struct {
	Status     int
	Code, Text string
}

func (e *hubError) Error() string { return e.Text }

func refusal(status int, code, text string) *hubError { return &hubError{status, code, text} }

var errUnavailable = refusal(503, "unavailable", "门户数据库暂时不可用，请稍后再试。")
