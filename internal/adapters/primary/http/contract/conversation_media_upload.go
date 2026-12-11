package contract

import (
	"net/http"
	"time"

	"github.com/danielgtaylor/huma/v2"
)

type ConversationAttachmentUploadRequest struct {
	DataBase64 string `json:"data_base64" minLength:"1" doc:"Base64-encoded attachment bytes. Maximum 25 MiB decoded."`
	Kind       string `json:"kind,omitempty" enum:"image,video,audio,document,file" doc:"Expected attachment kind; server verifies the actual bytes."`
	FileName   string `json:"file_name,omitempty" maxLength:"255" doc:"Original filename hint used only to distinguish supported document containers."`
}

type ConversationAttachmentUploadInput struct {
	BusinessID UUID `path:"business_id" format:"uuid"`
	Body       ConversationAttachmentUploadRequest
}

type ConversationMediaAssetView struct {
	ID        string `json:"id"`
	Kind      string `json:"kind" enum:"image,video,audio,document,file"`
	MimeType  string `json:"mime_type"`
	SizeBytes int64  `json:"size_bytes"`
	Width     int    `json:"width,omitempty"`
	Height    int    `json:"height,omitempty"`
	Status    string `json:"status"`
}

func registerConversationMediaUploadOperations(api huma.API, dispatcher DashboardOperationHandler) {
	register(api, dispatcher, huma.Operation{
		OperationID:     "uploadConversationAttachment",
		Method:          http.MethodPost,
		Path:            "/businesses/{business_id}/conversation-media/uploads",
		Tags:            []string{"ConversationMedia"},
		Summary:         "Upload a verified private conversation attachment",
		Security:        dashboardSecurity,
		DefaultStatus:   http.StatusCreated,
		MaxBodyBytes:    36 * 1024 * 1024,
		BodyReadTimeout: 120 * time.Second,
		Errors:          []int{http.StatusBadRequest, http.StatusUnauthorized, http.StatusForbidden, http.StatusUnprocessableEntity, http.StatusServiceUnavailable},
	}, ConversationAttachmentUploadInput{}, Single[ConversationMediaAssetView]{})
}
