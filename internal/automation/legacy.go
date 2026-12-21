package automation

// LegacyStep is the v1 step shape (kept to read old flows).
type LegacyStep struct {
	Type            string            `json:"type"`
	Params          map[string]string `json:"params,omitempty"`
	ContinueOnError bool              `json:"continue_on_error,omitempty"`
}

// v1 trigger and step names (legacy rows only).
const (
	triggerSchedule     = "schedule"
	TriggerNewObject    = "new_object"
	triggerDocPublished = "document_published"
	triggerManual       = "manual"
	triggerWebhook      = "webhook"

	StepAIText        = "ai_text"
	stepSiteCheck     = "site_check"
	stepMail          = "mail"
	stepTranslate     = "translate_object"
	stepTranslatePage = "translate_page"
	stepCreateObject  = "create_object"
	stepUpdateObject  = "update_object"
	stepPublishObject = "publish_object"
	stepDeleteObject  = "delete_object"
	stepHTTPRequest   = "http_request"
	StepLog           = "log"
	stepCreateDoc     = "create_document"
	stepUpdateDoc     = "update_document"
	stepPublishDoc    = "publish_document"
	stepDeleteDoc     = "delete_document"
)
