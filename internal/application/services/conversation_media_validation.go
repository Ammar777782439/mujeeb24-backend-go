package services

import (
	"bytes"
	"crypto/sha256"
	"errors"
	"image"
	_ "image/jpeg"
	_ "image/png"
	"net/http"
	"path/filepath"
	"strings"

	"github.com/Ammar777782439/mujeeb24-backend-go/internal/application/ports"
)

const maxConversationMediaBytes = 25 * 1024 * 1024

// verifyConversationMedia validates actual bytes. The supplied kind and filename
// are hints only; the stored MIME, checksum, dimensions and size are server-derived.
func verifyConversationMedia(data []byte, declaredKind, fileName string) (ports.VerifiedConversationMedia, string, error) {
	if len(data) == 0 || len(data) > maxConversationMediaBytes {
		return ports.VerifiedConversationMedia{}, "", errors.New("conversation media is empty or exceeds the size limit")
	}
	mimeType := detectConversationMediaMIME(data, fileName)
	kind := conversationMediaKindForMIME(mimeType)
	if kind == "" {
		return ports.VerifiedConversationMedia{}, "", errors.New("conversation media format is not supported")
	}
	if declaredKind != "" && !conversationMediaKindMatches(mimeType, declaredKind) {
		return ports.VerifiedConversationMedia{}, "", errors.New("declared attachment kind does not match the verified content")
	}
	if declaredKind != "" {
		kind = declaredKind
	}

	var width, height int
	if strings.HasPrefix(mimeType, "image/") {
		config, _, err := image.DecodeConfig(bytes.NewReader(data))
		if err != nil || config.Width < 1 || config.Height < 1 || config.Width > 12000 ||
			config.Height > 12000 || int64(config.Width)*int64(config.Height) > 16_000_000 {
			return ports.VerifiedConversationMedia{}, "", errors.New("conversation image dimensions are invalid")
		}
		if _, _, err := image.Decode(bytes.NewReader(data)); err != nil {
			return ports.VerifiedConversationMedia{}, "", errors.New("conversation image body is corrupt")
		}
		width, height = config.Width, config.Height
	}

	digest := sha256.Sum256(data)
	return ports.VerifiedConversationMedia{
		Kind: kind, MimeType: mimeType, SizeBytes: int64(len(data)), SHA256: digest[:],
		Width: width, Height: height,
	}, kind, nil
}

func detectConversationMediaMIME(data []byte, fileName string) string {
	ext := strings.ToLower(filepath.Ext(strings.TrimSpace(fileName)))

	if len(data) >= 12 && string(data[4:8]) == "ftyp" {
		if ext == ".m4a" {
			return "audio/mp4"
		}
		if ext == ".3gp" {
			return "video/3gpp"
		}
		if strings.Contains(string(data[8:12]), "qt") {
			return "video/quicktime"
		}
		return "video/mp4"
	}
	if len(data) >= 4 && bytes.Equal(data[:4], []byte{0x1a, 0x45, 0xdf, 0xa3}) {
		return "video/webm"
	}
	if len(data) >= 3 && string(data[:3]) == "ID3" || len(data) >= 2 && data[0] == 0xff && data[1]&0xe0 == 0xe0 {
		if ext == ".aac" {
			return "audio/aac"
		}
		return "audio/mpeg"
	}
	if len(data) >= 6 && string(data[:6]) == "#!AMR\n" {
		return "audio/amr"
	}
	if len(data) >= 12 && string(data[:4]) == "RIFF" && string(data[8:12]) == "WAVE" {
		return "audio/wav"
	}
	if len(data) >= 4 && string(data[:4]) == "OggS" {
		return "audio/ogg"
	}
	if len(data) >= 5 && string(data[:5]) == "%PDF-" {
		return "application/pdf"
	}
	if len(data) >= 5 && string(data[:5]) == "{\\rtf" {
		return "application/rtf"
	}
	if len(data) >= 8 && bytes.Equal(data[:8], []byte{0xd0, 0xcf, 0x11, 0xe0, 0xa1, 0xb1, 0x1a, 0xe1}) {
		switch ext {
		case ".doc":
			return "application/msword"
		case ".xls":
			return "application/vnd.ms-excel"
		case ".ppt":
			return "application/vnd.ms-powerpoint"
		}
	}
	if len(data) >= 4 && bytes.Equal(data[:4], []byte("PK\\x03\\x04")) {
		switch ext {
		case ".docx":
			return "application/vnd.openxmlformats-officedocument.wordprocessingml.document"
		case ".xlsx":
			return "application/vnd.openxmlformats-officedocument.spreadsheetml.sheet"
		case ".pptx":
			return "application/vnd.openxmlformats-officedocument.presentationml.presentation"
		default:
			return "application/zip"
		}
	}
	if len(data) >= 6 && bytes.HasPrefix(data, []byte("Rar!\\x1a\\x07")) {
		return "application/x-rar-compressed"
	}
	if len(data) >= 6 && bytes.Equal(data[:6], []byte{0x37, 0x7a, 0xbc, 0xaf, 0x27, 0x1c}) {
		return "application/x-7z-compressed"
	}

	detected := http.DetectContentType(data)
	if detected == "text/plain; charset=utf-8" || detected == "text/plain; charset=us-ascii" {
		return "text/plain"
	}
	return strings.TrimSpace(strings.Split(detected, ";")[0])
}

func conversationMediaKindForMIME(mimeType string) string {
	switch {
	case mimeType == "image/jpeg" || mimeType == "image/png":
		return "image"
	case strings.HasPrefix(mimeType, "video/"):
		return "video"
	case strings.HasPrefix(mimeType, "audio/"):
		return "audio"
	case mimeType == "application/pdf",
		mimeType == "application/msword",
		mimeType == "application/vnd.ms-excel",
		mimeType == "application/vnd.ms-powerpoint",
		mimeType == "application/vnd.openxmlformats-officedocument.wordprocessingml.document",
		mimeType == "application/vnd.openxmlformats-officedocument.spreadsheetml.sheet",
		mimeType == "application/vnd.openxmlformats-officedocument.presentationml.presentation",
		mimeType == "text/plain",
		mimeType == "application/rtf":
		return "document"
	case mimeType == "application/zip",
		mimeType == "application/x-rar-compressed",
		mimeType == "application/x-7z-compressed":
		return "file"
	default:
		return ""
	}
}

func conversationMediaKindMatches(mimeType, kind string) bool {
	if !validConversationAttachmentKind(kind) {
		return false
	}
	actual := conversationMediaKindForMIME(mimeType)
	if kind == "file" {
		return actual == "document" || actual == "file"
	}
	return actual == kind
}

func conversationMediaExtension(mimeType string) string {
	switch mimeType {
	case "image/jpeg":
		return ".jpg"
	case "image/png":
		return ".png"
	case "video/mp4":
		return ".mp4"
	case "video/quicktime":
		return ".mov"
	case "video/webm":
		return ".webm"
	case "video/3gpp":
		return ".3gp"
	case "audio/mpeg":
		return ".mp3"
	case "audio/mp4":
		return ".m4a"
	case "audio/aac":
		return ".aac"
	case "audio/amr":
		return ".amr"
	case "audio/wav":
		return ".wav"
	case "audio/ogg":
		return ".ogg"
	case "application/pdf":
		return ".pdf"
	case "application/msword":
		return ".doc"
	case "application/vnd.ms-excel":
		return ".xls"
	case "application/vnd.ms-powerpoint":
		return ".ppt"
	case "application/vnd.openxmlformats-officedocument.wordprocessingml.document":
		return ".docx"
	case "application/vnd.openxmlformats-officedocument.spreadsheetml.sheet":
		return ".xlsx"
	case "application/vnd.openxmlformats-officedocument.presentationml.presentation":
		return ".pptx"
	case "text/plain":
		return ".txt"
	case "application/rtf":
		return ".rtf"
	case "application/zip":
		return ".zip"
	case "application/x-rar-compressed":
		return ".rar"
	case "application/x-7z-compressed":
		return ".7z"
	default:
		return ""
	}
}

func conversationAttachmentAllowed(channel, kind string) bool {
	switch strings.ToLower(strings.TrimSpace(channel)) {
	case "facebook", "whatsapp":
		return validConversationAttachmentKind(kind)
	case "instagram":
		return kind == "image"
	default:
		return false
	}
}

func validConversationAttachmentKind(kind string) bool {
	switch kind {
	case "image", "video", "audio", "document", "file":
		return true
	default:
		return false
	}
}
