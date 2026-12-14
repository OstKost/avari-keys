# Server and public network monitoring

The admin node response retains `online` and `latency_ms` for compatibility. `latency_ms` measures the Slave API response, not ICMP. New fields:

- `server_status`: `state`, `checked_at`, `reason`; API unavailable is red, API responds but a configured VPN service is unavailable is yellow.
- `network_status`: aggregate assessment from the configured probe sources.
- `network_probes`: timestamped source samples containing DNS, public IP ICMP/TCP, and domain ICMP/TCP checks. Individual checks include target, success, latency and failure reason.

Configure the following environment variable on Master and the cascade gateway Slave using private deployment configuration:

```json
NETWORK_PROBE_TARGETS=[{"node_id":1,"domain":"vpn.example.test","port":443}]
```

The sample values are documentation placeholders. Each node ID must match the Master database. `domain` must be the public node domain. `ip` is optional: omit it to track the current public DNS address automatically after a VPS address change, or set a public unicast IP to enforce DNS-to-IP matching. `port` is a TCP service expected to be reachable publicly (for example the HTTPS API front end). This tests TCP connectivity, not a Hysteria UDP or AWG handshake. Both Master and gateway Slave inventories must use the same policy and domain. DNS-tracked samples select the first public DNS answer and use that same address for both IP and domain connectivity checks; private answers are never used. If DNS fails or has no public answer, connectivity checks fail without probing a fallback address.

Pinned samples always check connectivity to the configured IP. When the DNS answer includes that IP, the domain connectivity checks use the same validated address. A DNS failure or mismatch reports the DNS error on the domain checks and skips their ICMP and TCP requests.

Master runs probes from M0 in the background telemetry loop. Gateway Slave samples from S0 every 60 seconds and exposes cached results at authenticated `GET /api/v1/network/probes`. It accepts no request-supplied targets. Master retrieves that cache through the active cascade node API credentials. Without target configuration the UI shows no network data.

Green requires all checks to pass at both configured sources. Partial reachability, mismatched DNS, source failure, or any sample older than three minutes is yellow. Red requires all available sources to fail public ICMP/TCP checks. API service health is independent of this outcome. Neither a failed ICMP check nor these two network vantage points prove an ISP-wide block.

The UI shows the source and timestamp with diagnostics. Public network checks never execute as part of loading the node list. Before the first background server sample, `server_status` is unknown. Existing `online` behavior is retained for old clients.

## Pin public connectivity checks to the physical network

Set `NETWORK_PROBE_INTERFACE` independently on Master and gateway Slave to each machine's physical outbound interface name. No interface is assumed by the code. This prevents existing overlay routes to a public node address from making the public checks appear reachable through a VPN tunnel.

On Linux, ICMP uses `ping -I <interface>` and TCP sockets use `SO_BINDTODEVICE`. The selected interface is returned as `network_probes[].interface` and displayed alongside the source. DNS lookup still uses the host's system resolver; domain ICMP/TCP traffic is bound to the selected interface.

An absent setting preserves the system routing policy for compatibility. An unknown interface or configuring binding on a non-Linux platform produces an unknown source status with an explanatory error; probes do not silently fall back to the overlay. Socket binding permission errors are recorded as failed TCP checks. The service needs permission to bind sockets to the configured device.

## Address replacement procedure

After changing a node address, update the private `NETWORK_PROBE_TARGETS` deployment secret and runtime configuration on both probe sources: remove the pinned `ip` to follow DNS, or replace it with the new public address. Update DNS, deploy or restart the relevant services using the approved operational procedure, and inspect DNS, ICMP and TCP targets and timestamps from both sources in the admin view. A pinned address requires this inventory update on every replacement; the node card alone does not update it. Keep actual inventory and credentials out of the repository.
