package requests

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
)

// Refusal says how the ask route answers err: its status and its words. Other
// front doors of asking use it so a refusal means the same everywhere.
func (h *AskHandlers) Refusal(err error) (int, string) {
	rec := httptest.NewRecorder()
	h.askError(rec, err)
	return rec.Code, answerWords(rec)
}

// KindOff says the part of a title kind (movie, show) is switched off, and
// the words that tell it.
func (h *AskHandlers) KindOff(kind string) (bool, string) {
	if h.PartOff == nil {
		return false, ""
	}
	rec := httptest.NewRecorder()
	if !h.PartOff(rec, kind) {
		return false, ""
	}
	return true, answerWords(rec)
}

// answerWords reads the error or message words out of a recorded answer.
func answerWords(rec *httptest.ResponseRecorder) string {
	var body struct {
		Error   string `json:"error"`
		Message string `json:"message"`
	}
	_ = json.Unmarshal(rec.Body.Bytes(), &body)
	switch {
	case body.Error != "":
		return body.Error
	case body.Message != "":
		return body.Message
	}
	return http.StatusText(rec.Code)
}
