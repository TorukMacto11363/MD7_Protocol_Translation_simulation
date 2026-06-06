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
	reqBody := RegisterRequest{
		EndpointID: endpointID,
	}

	jsonData, err := json.Marshal(reqBody)
	if err != nil {
		return "", err
	}

	resp, err := http.Post(
		dtnRESTAddr+"/rest/register",
		"application/json",
		bytes.NewBuffer(jsonData),
	)
	if err != nil {
		return "", err
	}
	defer resp.Body.Close()

	var regResp RegisterResponse
	json.NewDecoder(resp.Body).Decode(&regResp)

	if regResp.Error != "" {
		return "", fmt.Errorf(regResp.Error)
	}

	return regResp.UUID, nil
}

func sendBundle(uuid string, destination string, message string) error {
	reqBody := BuildRequest{
		UUID: uuid,
		Arguments: BuildArguments{
			Destination:          destination,
			Source:               endpointID,
			CreationTimestampNow: true,
			Lifetime:             "24h",
			PayloadBlock:         message,
		},
	}

	jsonData, err := json.Marshal(reqBody)
	if err != nil {
		return err
	}

	resp, err := http.Post(
		dtnRESTAddr+"/rest/build",
		"application/json",
		bytes.NewBuffer(jsonData),
	)
	if err != nil {
		return err
	}
	defer resp.Body.Close()

	var buildResp BuildResponse
	json.NewDecoder(resp.Body).Decode(&buildResp)

	if buildResp.Error != "" {
		return fmt.Errorf(buildResp.Error)
	}

	return nil
}

func unregister(uuid string) error {
	reqBody := UnregisterRequest{
		UUID: uuid,
	}

	jsonData, err := json.Marshal(reqBody)
	if err != nil {
		return err
	}

	resp, err := http.Post(
		dtnRESTAddr+"/rest/unregister",
		"application/json",
		bytes.NewBuffer(jsonData),
	)
	if err != nil {
		return err
	}
	defer resp.Body.Close()

	return nil
}

func main() {
	fmt.Println("🚀 Starting DTN7 Bundle Injector...")

	uuid, err := register()
	if err != nil {
		fmt.Println("❌ Registration failed:", err)
		os.Exit(1)
	}
	fmt.Println("✅ Registered as", endpointID)
	fmt.Println("📋 UUID:", uuid)

	destination := "dtn://test/bridge"
	message := "hello from Go injector!"

	fmt.Println("📤 Sending bundle to", destination)
	err = sendBundle(uuid, destination, message)
	if err != nil {
		fmt.Println("❌ Failed to send bundle:", err)
		os.Exit(1)
	}
	fmt.Println("✅ Bundle sent successfully!")
	fmt.Println("   To:     ", destination)
	fmt.Println("   Message:", message)

	err = unregister(uuid)
	if err != nil {
		fmt.Println("❌ Unregister failed:", err)
		os.Exit(1)
	}
	fmt.Println("👋 Unregistered cleanly")
}
