package main

import (
	"bytes"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"net/http"
	"time"
)

const (
	dtnRESTAddr = "http://localhost:8080" //address of dtnd rest API
	endpointID  = "dtn://test/bridge"     //end point ID of the bridge
)

type RegisterRequest struct {
	EndpointID string `json:"endpoint_id"`
}

type RegisterResponse struct {
	UUID  string `json:"uuid"`
	Error string `json:"error"`
}

type FetchRequest struct {
	UUID string `json:"uuid"`
}

type FetchResponse struct {
	Bundles []Bundle `json:"bundles"`
	Error   string   `json:"error"`
}

type Bundle struct {
	PrimaryBlock PrimaryBlock `json:"primaryBlock"`
	PayloadBlock PayloadBlock `json:"payloadBlock"`
}

type PrimaryBlock struct { //sender and receiver
	Destination string `json:"destination"`
	Source      string `json:"source"`
}

type PayloadBlock struct {
	Data string `json:"data"`
}

// replicate the maunual curl process with register function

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

//fetch bundles with dtn rest API, decode the payload

func fetchBundles(uuid string) ([]Bundle, error) {
	reqBody := FetchRequest{
		UUID: uuid,
	}

	jsonData, err := json.Marshal(reqBody)
	if err != nil {
		return nil, err
	}

	resp, err := http.Post(
		dtnRESTAddr+"/rest/fetch",
		"application/json",
		bytes.NewBuffer(jsonData),
	)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()

	var fetchResp FetchResponse
	json.NewDecoder(resp.Body).Decode(&fetchResp)

	if fetchResp.Error != "" {
		return nil, fmt.Errorf(fetchResp.Error)
	}

	return fetchResp.Bundles, nil
}

func main() {
	fmt.Println(".......Starting DTN7 Bridge Client...")

	uuid, err := register()
	if err != nil {
		fmt.Println("oops registration failed:", err)
		return
	}
	fmt.Println("Registered as", endpointID)
	fmt.Println("UUID:", uuid)
	fmt.Println("Listening for bundles...")

	for { //infinite loop to fetch bundles every 2 seconds
		bundles, err := fetchBundles(uuid)
		if err != nil {
			fmt.Println("oops Fetch error:", err)
			time.Sleep(2 * time.Second)
			continue
		}
		// if found bundles process them
		for _, bundle := range bundles {
			fmt.Println(".....Bundle received at", time.Now().Format("2006-01-02 15:04:05"))
			fmt.Println("   From:", bundle.PrimaryBlock.Source)
			fmt.Println("   To:  ", bundle.PrimaryBlock.Destination)

			payload, err := base64.StdEncoding.DecodeString(bundle.PayloadBlock.Data)
			if err != nil {
				fmt.Println("oops Could not decode payload:", err)
				continue
			}
			fmt.Println("   Message:", string(payload))
		}

		time.Sleep(2 * time.Second)
	}
}
