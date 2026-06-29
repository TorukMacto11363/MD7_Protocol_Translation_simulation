// Package main is a standalone DTN7 bundle injector utility.
//
// This tool registers a temporary endpoint with dtnd, sends one bundle to
// a destination EID, and unregisters cleanly. It is useful for testing the
// bridge without needing the dtnclient command-line tool.
//
// In the main simulation proof, dtnclient is used instead of this tool.
// This injector is kept as a reference showing how to interact with the
// DTN7 REST API from Go code.
//
// Usage:
//
//	go run main.go
package main

import (
	"bytes"
	"encoding/json"
	"fmt"
	"net/http"
	"os"
)

const (
	dtnRESTAddr = "http://localhost:8080"
	endpointID  = "dtn://test/injector"
	destination = "dtn://test/bridge1"
)

type RegisterRequest struct {
	EndpointID string `json:"endpoint_id"`
}

type RegisterResponse struct {
	UUID  string `json:"uuid"`
	Error string `json:"error"`
}

type BuildRequest struct {
	UUID      string         `json:"uuid"`
	Arguments BuildArguments `json:"arguments"`
}

type BuildArguments struct {
	Destination          string `json:"destination"`
	Source               string `json:"source"`
	CreationTimestampNow bool   `json:"creation_timestamp_now"`
	Lifetime             string `json:"lifetime"`
	PayloadBlock         string `json:"payload_block"`
}

type BuildResponse struct {
	Error string `json:"error"`
}

type UnregisterRequest struct {
	UUID string `json:"uuid"`
}

func register() (string, error) {
	body, _ := json.Marshal(RegisterRequest{EndpointID: endpointID})
	resp, err := http.Post(dtnRESTAddr+"/rest/register", "application/json", bytes.NewBuffer(body))
	if err != nil {
		return "", err
	}
	defer resp.Body.Close()

	var result RegisterResponse
	json.NewDecoder(resp.Body).Decode(&result)
	if result.Error != "" {
		return "", fmt.Errorf("%s", result.Error)
	}
	return result.UUID, nil
}

func sendBundle(uuid, message string) error {
	body, _ := json.Marshal(BuildRequest{
		UUID: uuid,
		Arguments: BuildArguments{
			Destination:          destination,
			Source:               endpointID,
			CreationTimestampNow: true,
			Lifetime:             "24h",
			PayloadBlock:         message,
		},
	})

	resp, err := http.Post(dtnRESTAddr+"/rest/build", "application/json", bytes.NewBuffer(body))
	if err != nil {
		return err
	}
	defer resp.Body.Close()

	var result BuildResponse
	json.NewDecoder(resp.Body).Decode(&result)
	if result.Error != "" {
		return fmt.Errorf("%s", result.Error)
	}
	return nil
}

func unregister(uuid string) {
	body, _ := json.Marshal(UnregisterRequest{UUID: uuid})
	resp, err := http.Post(dtnRESTAddr+"/rest/unregister", "application/json", bytes.NewBuffer(body))
	if err == nil {
		resp.Body.Close()
	}
}

func main() {
	fmt.Println("DTN7 Bundle Injector")
	fmt.Printf("Sending to: %s\n\n", destination)

	uuid, err := register()
	if err != nil {
		fmt.Println("Registration failed:", err)
		os.Exit(1)
	}
	fmt.Printf("Registered as %s\n", endpointID)

	message := "Hello from the DTN7 injector"
	if err := sendBundle(uuid, message); err != nil {
		fmt.Println("Send failed:", err)
		os.Exit(1)
	}
	fmt.Printf("Bundle sent: %q\n", message)

	unregister(uuid)
	fmt.Println("Done")
}
