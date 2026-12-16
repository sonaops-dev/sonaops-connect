package gateway

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"unicode/utf8"

	"github.com/sonaops/sonaops-connect/internal/contract"
)

func readNDJSON(ctx context.Context, body io.Reader, maxRecord int, maxBytes int64, activity chan<- struct{}, out chan<- sseUnit) {
	defer close(out)
	state, _ := ctx.Value(transferContextKey{}).(*transferState)
	reader := bufio.NewScanner(&streamReader{
		reader: body,
		budget: byteBudget{remaining: maxBytes, exceeded: errStreamByteBudget, transfer: state},
		onRead: func() {
			select {
			case activity <- struct{}{}:
			default:
			}
		},
	})
	reader.Buffer(make([]byte, min(maxRecord, 4096)), maxRecord+1)
	reader.Split(func(data []byte, atEOF bool) (int, []byte, error) {
		index := bytes.IndexByte(data, '\n')
		if index < 0 {
			if len(data) >= maxRecord {
				return 0, nil, errStreamByteBudget
			}
			if atEOF && len(data) > 0 {
				return 0, nil, errors.New("NDJSON record missing final newline")
			}
			return 0, nil, nil
		}
		if index+1 > maxRecord {
			return 0, nil, errStreamByteBudget
		}
		record := bytes.TrimSuffix(data[:index], []byte{'\r'})
		if len(record) == 0 || bytes.IndexByte(record, '\r') >= 0 || !utf8.Valid(record) {
			return 0, nil, errors.New("invalid NDJSON record framing")
		}
		return index + 1, record, nil
	})
	send := func(unit sseUnit) bool {
		select {
		case out <- unit:
			return true
		case <-ctx.Done():
			return false
		}
	}
	for reader.Scan() {
		if !send(sseUnit{event: &sseEvent{data: bytes.Clone(reader.Bytes())}}) {
			return
		}
	}
	if err := reader.Err(); err != nil {
		send(sseUnit{err: err})
	}
}

func (item *route) ndjsonRecord(data []byte, token string, evaluation *contract.EvaluationBudget) ([]byte, bool, error) {
	value, complete, err := item.plan.ProjectRecordWithBudget(data, evaluation)
	if err != nil {
		return nil, false, err
	}
	value = item.redactBackend(value, token)
	finalComplete, err := item.plan.ValidatePublicRecord(value)
	if err != nil {
		return nil, false, err
	}
	if complete != finalComplete {
		return nil, false, contract.ErrInvalidUpstreamResponse
	}
	raw, err := json.Marshal(value)
	return append(raw, '\n'), complete, err
}
