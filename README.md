# MD7 Bridge — Simulation

**Software simulation of the MD7 protocol translation bridge between Meshtastic and DTN7**

This repo proves the core protocol translation and fragmentation logic in pure software
on a single machine — no hardware, no LoRa radio, no Raspberry Pi required.

**Status: COMPLETE** — 600-byte bundle delivered through simulated Meshtastic mesh, proven on 2026-06-27.

---

## What this proves

A DTN7 bundle injected at dtnd1 was:
- Fetched by Bridge 1
- Fragmented into 8 pieces using JSON encoding
- Relayed through two fake Meshtastic nodes over TCP
- Reassembled by Bridge 2
- Delivered to dtnd2 as a new DTN bundle
- Retrieved by dtnclient — Content: 600 bytes of 'A'

This proves the protocol translation logic, fragmentation algorithm, and DTN7 REST API
integration are correct, independently of any hardware or radio constraints.

---

## Why simulation first?

Hardware debugging is slow and expensive. The LoRa radio is unreliable, has a 1% duty cycle
limit under EU868 regulations, and debugging requires physical access to two Raspberry Pi units.
By validating the entire logic chain in simulation first, we confirmed the design was correct
before touching hardware.

The simulation also gives anyone without the specific hardware a way to run and understand
the system. Clone the repo, install DTN7, run five terminal commands — and you can see the
full protocol translation in action.

---

## Simulation vs hardware — what changed and why

| Component | Simulation (this repo) | Hardware |
|---|---|---|
| Transport | TCP connections between Go processes | Real 868 MHz LoRa radio |
| Meshtastic nodes | `fake_meshtastic` Go programs | Heltec WiFi LoRa 32 V3 devices |
| Fragment encoding | JSON — human readable | Binary — compact, 50 bytes max |
| Fragment data size | 80 bytes | 38 bytes |
| Meshtastic interface | Not needed | Python sidecar (PKC workaround) |
| Payload proven | 600 bytes, 8 fragments | 5 bytes, 1 fragment |
| Duty cycle | Not applicable | EU868 1% limits burst transmissions |

### Why JSON encoding in simulation but binary in hardware?

**JSON** is used in simulation because there are no size constraints over TCP. A JSON fragment
with 80 bytes of data looks like this — readable and easy to debug:

```json
{"BundleID":"a3f82b1c11223344","Index":0,"Total":8,"PayloadSize":600,"Data":"QUFBQQ..."}
```

This encodes to approximately 160-180 bytes. Over a TCP connection this is no problem.

**Binary** is used in hardware because LoRa radio packets have a strict size limit. Testing
on the Heltec V3 devices with Meshtastic firmware 2.7.15 (PKC enabled) showed that only
packets under approximately 50 bytes were reliably received. The binary format encodes
the same fragment metadata in only 12 bytes of fixed header:

```
[8 bytes BundleID][1 byte Index][1 byte Total][2 bytes PayloadSize][N bytes Data]
= 12 + 38 = 50 bytes total
```

JSON at 160-180 bytes fails on hardware. Binary at 50 bytes works. This is a real hardware
constraint that drove a concrete design decision — the simulation helped us isolate and
understand it.

### What is NOT in this repo (hardware-only)

- `internal/meshtastic/serial_client.go` — the Go Unix socket client for the Python sidecar.
  Not needed because there is no real Meshtastic device to connect to.

- `meshtastic_bridge.py` — the Python sidecar that handles Heltec serial communication and
  PKC encryption. Not needed because the fake Meshtastic nodes communicate over TCP.

These components exist only to work around the PKC issue on the specific hardware used in
this project. The protocol translation logic is identical — only the transport layer changes.

---

## Architecture

```
dtnclient
    ↓ inject bundle
  dtnd1 (port 8080)
    ↓ HTTP REST fetch
  Bridge 1 (:9000)
    ↓ TCP — JSON fragments with 4-byte length prefix
  FakeMeshtasticNode1 (relay mode)
    ↓ TCP relay — simulates LoRa radio hop
  FakeMeshtasticNode2 (receive mode, :9002)
    ↓ TCP — same JSON fragments
  Bridge 2 (:9001)
    ↓ HTTP REST build
  dtnd2 (port 8081)
    ↓ HTTP REST fetch
dtnclient
```

### Why two fake Meshtastic nodes?

In real hardware, there is a physical radio link between two Heltec devices. One device
transmits, the other receives over the air. In simulation we model this with two Go processes:

- **FakeMeshtasticNode1 (relay mode)** — connects to Bridge1, receives JSON fragments,
  and forwards them to Node2 over a second TCP connection. Models Heltec Node1 transmitting.

- **FakeMeshtasticNode2 (receive mode)** — listens for Node1's relay connection, receives
  the forwarded fragments, and passes them to Bridge2. Models Heltec Node2 receiving.

The TCP relay between Node1 and Node2 is what represents the LoRa radio link in simulation.

---

## File structure

```
md7-bridge-simulation/
├── cmd/
│   ├── gateway/
│   │   └── main.go              Bridge 1 and Bridge 2 — same binary, different arguments
│   ├── fake_meshtastic/
│   │   └── main.go              Simulated Meshtastic nodes (relay + receive modes)
│   └── injector/
│       └── main.go              Utility: injects a test bundle via DTN7 REST API
├── internal/
│   ├── meshtastic/
│   │   ├── packet.go            Address translation: NodeIDToEID / EIDToNodeID (Goal 1)
│   │   └── packet_test.go       Tests: proves round-trip address translation is correct
│   └── fragment/
│       ├── fragmenter.go        JSON fragment encoding (MAX_FRAGMENT_SIZE = 80 bytes)
│       ├── reassembler.go       Out-of-order fragment reassembly with timeout
│       └── fragment_test.go     Tests: fragmentation, reassembly in/out of order, boundaries
├── config/
│   ├── dtnd1.toml               DTN7 config — source node (dtn://test/, port 8080)
│   └── dtnd2.toml               DTN7 config — destination node (dtn://node2/, port 8081)
├── go.mod
└── README.md
```

Note: `serial_client.go` is NOT in this repo — it is hardware-only code that connects
to the Python sidecar. The simulation uses direct TCP connections instead.

---

## Setup

### DTN7

```bash
git clone https://github.com/dtn7/dtn7-go
cd dtn7-go && go install ./...
# dtnd and dtnclient will be available as commands
```

### Build

```bash
git clone https://github.com/TorukMacto11363/MD7_Protocol_Translation_simulation
cd MD7_Protocol_Translation_simulation
go build ./...
```

---

## Running the simulation

Open 6 terminals in the project directory. Run them in order.

**Terminal 1 — dtnd1 (source DTN node):**
```bash
pkill -f dtnd 2>/dev/null; rm -f /tmp/dtnd.socket; rm -rf /tmp/dtn_store
cd MD7_Protocol_Translation_simulation && dtnd config/dtnd1.toml
```

**Terminal 2 — dtnd2 (destination DTN node):**
```bash
pkill -f dtnd 2>/dev/null; rm -f /tmp/dtnd2.socket; rm -rf /tmp/dtn_store2
cd MD7_Protocol_Translation_simulation && dtnd config/dtnd2.toml
```

**Terminal 3 — Bridge 1 (translates DTN→Meshtastic):**
```bash
cd MD7_Protocol_Translation_simulation
go run cmd/gateway/main.go :9000 dtn://test/bridge1 http://localhost:8080/rest
```

**Terminal 4 — Bridge 2 (translates Meshtastic→DTN):**
```bash
cd MD7_Protocol_Translation_simulation
go run cmd/gateway/main.go :9001 dtn://node2/bridge http://localhost:8081/rest
```

**Terminal 5 — FakeMeshtasticNode2 (start before Node1):**
```bash
cd MD7_Protocol_Translation_simulation
go run cmd/fake_meshtastic/main.go localhost:9001 receive :9002
```

**Terminal 6 — FakeMeshtasticNode1 (relay mode):**
```bash
cd MD7_Protocol_Translation_simulation
go run cmd/fake_meshtastic/main.go localhost:9000 relay localhost:9002
```

**Terminal 7 — Register app endpoint and inject a bundle:**
```bash
# Register receiving endpoint BEFORE injecting
UUID2=$(curl -s http://localhost:8081/rest/register -X POST \
  -H "Content-Type: application/json" \
  -d '{"endpoint_id":"dtn://node2/app"}' | python3 -c "import sys,json; print(json.load(sys.stdin)['uuid'])")
echo "UUID: $UUID2"

# Inject 600-byte test bundle
python3 -c "import sys; sys.stdout.write('A' * 600)" > /tmp/test_600.txt
dtnclient create -a /tmp/dtnd.socket -s "dtn://test/" -d "dtn://test/bridge1" -p /tmp/test_600.txt
```

**Watch Bridge 2 (Terminal 4) for:**
```
[REASSEMBLER] Bundle xxxxxxxx complete — reassembled 600 bytes
╔══════════════════════════════════════════╗
║  BUNDLE DELIVERED TO DTN2 SUCCESSFULLY   ║
╚══════════════════════════════════════════╝
```

**Terminal 7 — Retrieve the delivered bundle:**
```bash
curl -s http://localhost:8081/rest/fetch -X POST \
  -H "Content-Type: application/json" \
  -d "{\"uuid\":\"$UUID2\"}" | python3 -c "
import sys,json,base64
data=json.load(sys.stdin)
bundles=data.get('bundles') or []
print('Bundles received:', len(bundles))
if bundles:
    p=base64.b64decode(bundles[0]['payloadBlock']['data'])
    print('Size:', len(p), 'bytes')
    print('Content preview:', p[:20])
"
```

**Expected output:**
```
Bundles received: 1
Size: 600 bytes
Content preview: b'AAAAAAAAAAAAAAAAAAAA'
```

> Note: register UUID2 before injecting — dtnd delivers each bundle only once per
> registered endpoint. If you inject first, Bridge 2 may consume the bundle before
> your UUID2 registration is active.

---

## Protocol translation explained

Three things happen as a bundle moves through the system:

**1. Address translation** — Meshtastic uses 32-bit integer node IDs (e.g. `0xA3F82B1C`).
DTN7 uses URI-style Endpoint IDs (e.g. `dtn://meshtastic/a3f82b1c`). The conversion functions
in `packet.go` map between them:
- `NodeIDToEID(0xA3F82B1C)` → `"dtn://meshtastic/a3f82b1c"` (Meshtastic → DTN7)
- `EIDToNodeID("dtn://meshtastic/a3f82b1c")` → `0xA3F82B1C` (DTN7 → Meshtastic)

`packet_test.go` contains a `TestRoundTrip` test that proves these two functions are
proper inverses — no information is lost in the translation.

In the current bridge implementation, the bridge uses its own fixed EIDs for routing
(`dtn://test/bridge1`, `dtn://node2/bridge`). The node ID translation functions are
implemented and tested — they are the foundation for future direct-addressing extensions.

**2. Data framing** — A BPv7 bundle (CBOR-encoded, managed by dtnd) has its payload extracted
by Bridge 1 via the REST API. The payload bytes travel through Meshtastic as fragments and are
re-wrapped into a new BPv7 bundle by Bridge 2. The bridge sits at the boundary between the
two protocol worlds.

**3. Fragmentation** — Large DTN payloads are split into 80-byte chunks. Each chunk is wrapped
in a Fragment struct carrying the BundleID, position, and total count needed for reassembly.
Fragments are sent individually as JSON-encoded Meshtastic payloads. The reassembler on the
receiving side collects them in any order and reconstructs the original payload.

## Running the unit tests

```bash
cd md7-bridge-simulation
go test ./...
```

Expected output:
```
--- PASS: TestNodeIDToEID
--- PASS: TestEIDToNodeID
--- PASS: TestRoundTrip
--- PASS: TestMeshPacketToBundle
--- PASS: TestBundleToMeshPacket
--- PASS: TestFragmentSmallPayload
--- PASS: TestFragmentLargePayload
--- PASS: TestReassembleInOrder
--- PASS: TestReassembleOutOfOrder
--- PASS: TestFragmentBoundary
ok  github.com/TorukMacto/md7-bridge/internal/fragment
ok  github.com/TorukMacto/md7-bridge/internal/meshtastic
```

The tests prove correctness of the address translation and fragmentation logic
independently of any running DTN7 daemon or Meshtastic hardware.