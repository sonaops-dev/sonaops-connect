package server

import (
	"encoding/json"
	"errors"
	"net/http"

	"github.com/sonaops/sonaops-connect/internal/contract"
)

func simulateWebSocketSample(plan *contract.Plan, fixture candidateFixture, budget *contract.EvaluationBudget) (contract.Result, error) {
	limits := plan.WebSocketLimits()
	if fixture.Status != http.StatusSwitchingProtocols || len(fixture.Messages) < 2 ||
		len(fixture.Messages) > min(32, limits.MaxMessages) || fixture.Raw != nil ||
		fixture.Records != nil || len(fixture.Body) != 0 || len(fixture.Events) != 0 {
		return contract.Result{}, errors.New("supply a bounded WebSocket fixture with HTTP 101 and both message directions")
	}
	projected := make([]map[string]any, 0, len(fixture.Messages))
	var count int64
	var haveClient, haveServer bool
	for _, message := range fixture.Messages {
		fromClient := message.Direction == "client_to_upstream"
		if !fromClient && message.Direction != "upstream_to_client" {
			return contract.Result{}, errors.New("invalid WebSocket fixture message direction")
		}
		output, err := plan.ProjectWebSocket(fromClient, message.Data, budget)
		if err != nil {
			return contract.Result{}, err
		}
		encoded, err := json.Marshal(output)
		if err != nil {
			return contract.Result{}, err
		}
		count += int64(len(message.Data) + len(encoded))
		if count > limits.MaxBytes {
			return contract.Result{}, errors.New("WebSocket fixture exceeds session byte budget")
		}
		haveClient = haveClient || fromClient
		haveServer = haveServer || !fromClient
		projected = append(projected, map[string]any{"direction": message.Direction, "data": output})
	}
	if !haveClient || !haveServer {
		return contract.Result{}, errors.New("WebSocket fixture must demonstrate both directions")
	}
	return contract.Result{Status: http.StatusSwitchingProtocols, Code: "OK", Data: map[string]any{"messages": projected}}, nil
}
