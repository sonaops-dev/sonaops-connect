package contract

import (
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"errors"
	"slices"
	"strings"
)

const (
	TaskFileReference = "reference"
	TaskFileRaw       = "raw_sha256_atomic"
)

func (t *TaskOperation) UsesRawFile() bool {
	return t != nil && t.Role == "submit" && t.FileInput == TaskFileRaw
}

func validateTaskFileSubmit(r Route) error {
	if r.Task.UsesRawFile() {
		if r.PublicRequest.Format != "raw" || r.UpstreamRequest.Format != "raw" ||
			!r.PublicRequest.BodyRequired || !r.UpstreamRequest.BodyRequired {
			return errors.New("atomic Raw task submit requires a required Raw request on both sides")
		}
		return nil
	}
	if r.PublicRequest.Format != "json" {
		return errors.New("task submission requires JSON unless it declares validated atomic Raw acceptance")
	}
	if r.Task.FileInput != TaskFileReference {
		return nil
	}
	for _, spec := range []RequestSpec{r.PublicRequest, r.UpstreamRequest} {
		if spec.Format != "json" || !spec.BodyRequired || spec.Body == nil || spec.Body.Type != "object" || spec.Body.Nullable {
			return errors.New("file-reference task submit requires a non-null JSON object on both sides")
		}
		for _, name := range []string{"file_id", "content_sha256"} {
			field, exists := spec.Body.Properties[name]
			if !exists || !slices.Contains(spec.Body.Required, name) || field.Type != "string" || field.Nullable {
				return errors.New("file-reference task submit requires non-null file_id and content_sha256 string fields")
			}
		}
	}
	for _, name := range []string{"body.file_id", "body.content_sha256"} {
		hasBinding := slices.ContainsFunc(r.Bindings, func(b Binding) bool {
			return b.Source.Kind == "public" && b.Source.Expression == nil && b.Source.Conversion == nil &&
				b.Source.Ref == b.Target && (b.Target == name || b.Target == "body")
		})
		if !hasBinding {
			return errors.New("file reference and digest must be bound without modification")
		}
	}
	return nil
}

func (t *TaskOperation) fileInputDigest(input RequestValues) (*[sha256.Size]byte, error) {
	if t == nil || t.Role != "submit" || t.FileInput == "" {
		return nil, nil
	}
	if t.UsesRawFile() {
		values := input.Headers.Values("Content-Digest")
		if len(values) != 1 {
			return nil, &ValidationError{"header.Content-Digest", "exactly one sha-256 Content-Digest is required"}
		}
		digest, ok := ParseSHA256ContentDigest(values[0])
		if !ok {
			return nil, &ValidationError{"header.Content-Digest", "invalid sha-256 Content-Digest"}
		}
		if input.Raw != nil && input.Raw.Summary != nil && input.Raw.Summary.SHA256 != "sha256:"+hex.EncodeToString(digest[:]) {
			return nil, &ValidationError{"header.Content-Digest", "Content-Digest does not match the supplied content"}
		}
		return &digest, nil
	}
	body, _ := input.Body.(map[string]any)
	fileID, _ := body["file_id"].(string)
	digest, _ := body["content_sha256"].(string)
	if len(fileID) == 0 || len(fileID) > 128 || !Segment(fileID) {
		return nil, &ValidationError{"body.file_id", "invalid file reference"}
	}
	raw, err := hex.DecodeString(digest)
	if err != nil || len(raw) != sha256.Size || hex.EncodeToString(raw) != digest {
		return nil, &ValidationError{"body.content_sha256", "expected a lowercase hexadecimal SHA-256 digest"}
	}
	return nil, nil
}

func ParseSHA256ContentDigest(header string) ([sha256.Size]byte, bool) {
	const prefix = "sha-256=:"
	var digest [sha256.Size]byte
	value, ok := strings.CutPrefix(strings.Trim(header, " \t"), prefix)
	if !ok || len(value) != base64.StdEncoding.EncodedLen(sha256.Size)+1 || !strings.HasSuffix(value, ":") {
		return digest, false
	}
	value = strings.TrimSuffix(value, ":")
	raw, err := base64.StdEncoding.Strict().DecodeString(value)
	if err != nil || len(raw) != sha256.Size || base64.StdEncoding.EncodeToString(raw) != value {
		return digest, false
	}
	copy(digest[:], raw)
	return digest, true
}

func SHA256ContentDigest(digest [sha256.Size]byte) string {
	return "sha-256=:" + base64.StdEncoding.EncodeToString(digest[:]) + ":"
}
