package main

import (
	"context"
	"encoding/asn1"
	"fmt"
	"homelab-agent/internal/config"
	"net"
	"strings"
	"time"
)

type switchPortBinding struct {
	switchID   string
	switchName string
	portNum    int
	portLabel  string
}

// Minimal pure-Go SNMPv2c GetNext walker (zero external dependencies) for
// Q-BRIDGE-MIB (1.3.6.1.2.1.17.7.1.2.2.1.2) and BRIDGE-MIB (1.3.6.1.2.1.17.4.3.1.2).

type snmpVarBind struct {
	OID   asn1.ObjectIdentifier
	Value asn1.RawValue
}

type snmpPDU struct {
	RequestID   int
	ErrorStatus int
	ErrorIndex  int
	VarBinds    []snmpVarBind
}

type snmpMessage struct {
	Version   int
	Community []byte
	PDU       asn1.RawValue
}

func oidHasPrefix(oid, prefix asn1.ObjectIdentifier) bool {
	if len(oid) < len(prefix) {
		return false
	}
	for i := range prefix {
		if oid[i] != prefix[i] {
			return false
		}
	}
	return true
}

func snmpWalkInt(ctx context.Context, ip, community string, root asn1.ObjectIdentifier) (map[string]int, bool) {
	d := net.Dialer{Timeout: 1500 * time.Millisecond}
	conn, err := d.DialContext(ctx, "udp", net.JoinHostPort(ip, "161"))
	if err != nil {
		return nil, false
	}
	defer conn.Close()

	res := make(map[string]int)
	curOID := root
	reqID := 100
	buf := make([]byte, 4096)
	gotAny := false

	for step := 0; step < 512; step++ {
		if ctx.Err() != nil {
			break
		}
		reqID++
		pdu := snmpPDU{
			RequestID: reqID,
			VarBinds: []snmpVarBind{
				{OID: curOID, Value: asn1.RawValue{Tag: asn1.TagNull}},
			},
		}
		pduBytes, err := asn1.Marshal(pdu)
		if err != nil {
			break
		}
		// Replace SEQUENCE tag (0x30) with SNMP GetNextRequest-PDU context-specific tag 1 (0xA1)
		pduBytes[0] = 0xA1
		msg := snmpMessage{
			Version:   1, // SNMPv2c
			Community: []byte(community),
			PDU:       asn1.RawValue{FullBytes: pduBytes},
		}
		pkt, err := asn1.Marshal(msg)
		if err != nil {
			break
		}
		_ = conn.SetDeadline(time.Now().Add(1500 * time.Millisecond))
		if _, err := conn.Write(pkt); err != nil {
			break
		}
		n, err := conn.Read(buf)
		if err != nil || n == 0 {
			break
		}
		var respMsg snmpMessage
		if _, err := asn1.Unmarshal(buf[:n], &respMsg); err != nil {
			break
		}
		// Rewrite GetResponse-PDU tag (0xA2) to SEQUENCE (0x30) for standard asn1.Unmarshal
		respBytes := append([]byte(nil), respMsg.PDU.FullBytes...)
		if len(respBytes) == 0 {
			break
		}
		respBytes[0] = 0x30
		var respPDU snmpPDU
		if _, err := asn1.Unmarshal(respBytes, &respPDU); err != nil || respPDU.ErrorStatus != 0 || len(respPDU.VarBinds) == 0 {
			break
		}
		vb := respPDU.VarBinds[0]
		if !oidHasPrefix(vb.OID, root) || vb.OID.Equal(curOID) {
			break
		}
		if vb.Value.Class == asn1.ClassContextSpecific {
			// endOfMibView / noSuchObject / noSuchInstance
			break
		}
		var val int
		if _, err := asn1.Unmarshal(vb.Value.FullBytes, &val); err == nil {
			gotAny = true
			// Last 6 OID arcs are MAC address bytes in both Q-BRIDGE-MIB and BRIDGE-MIB
			if len(vb.OID) >= len(root)+6 {
				tail := vb.OID[len(vb.OID)-6:]
				mac := fmt.Sprintf("%02X:%02X:%02X:%02X:%02X:%02X",
					tail[0], tail[1], tail[2], tail[3], tail[4], tail[5])
				res[mac] = val
			}
		}
		curOID = vb.OID
	}
	return res, gotAny
}

func pollSwitchTopology(ctx context.Context, site *config.SiteConfig) (map[string]switchPortBinding, []SwitchNodeTelemetry) {
	if site == nil || len(site.SwitchNodes) == 0 {
		return nil, nil
	}
	gwMAC := strings.ToUpper(strings.TrimSpace(readTrim("/sys/class/net/br-lan/address")))
	qBridgeOID := asn1.ObjectIdentifier{1, 3, 6, 1, 2, 1, 17, 7, 1, 2, 2, 1, 2}
	bridgeOID := asn1.ObjectIdentifier{1, 3, 6, 1, 2, 1, 17, 4, 3, 1, 2}

	bindings := make(map[string]switchPortBinding)
	nodes := make([]SwitchNodeTelemetry, 0, len(site.SwitchNodes))

	for _, sw := range site.SwitchNodes {
		nt := SwitchNodeTelemetry{
			ID:         sw.ID,
			Name:       sw.Name,
			Model:      sw.Model,
			Location:   sw.Location,
			IP:         sw.IP,
			MAC:        strings.ToUpper(strings.TrimSpace(sw.MAC)),
			UplinkNode: sw.UplinkNode,
		}
		if sw.IP == "" || sw.SNMPCommunity == "" {
			nodes = append(nodes, nt)
			continue
		}
		swCtx, cancel := context.WithTimeout(ctx, 4*time.Second)
		macPort, ok := snmpWalkInt(swCtx, sw.IP, sw.SNMPCommunity, qBridgeOID)
		if !ok || len(macPort) == 0 {
			macPort, ok = snmpWalkInt(swCtx, sw.IP, sw.SNMPCommunity, bridgeOID)
		}
		cancel()
		if !ok || len(macPort) == 0 {
			nodes = append(nodes, nt)
			continue
		}
		nt.Online = true

		// Identify uplink port (port seeing router br-lan MAC, or fallback to port with most MACs)
		uplinkPort := 0
		if gwMAC != "" {
			if p, found := macPort[gwMAC]; found {
				uplinkPort = p
			}
		}
		selfPort := 0
		if nt.MAC != "" {
			if p, found := macPort[nt.MAC]; found {
				selfPort = p
			}
		}
		if uplinkPort == 0 {
			portCounts := make(map[int]int)
			maxCount := 0
			for mac, p := range macPort {
				if p == selfPort || mac == nt.MAC {
					continue
				}
				portCounts[p]++
				if portCounts[p] > maxCount {
					maxCount = portCounts[p]
					uplinkPort = p
				}
			}
		}
		if uplinkPort > 0 {
			nt.UplinkPort = fmt.Sprintf("Port %d", uplinkPort)
		}

		// Attribute all downstream MACs (ports != uplinkPort && != selfPort) to this switch
		for mac, p := range macPort {
			if p <= 0 || p == uplinkPort || p == selfPort || mac == nt.MAC || mac == gwMAC {
				continue
			}
			// Prefer the more specific downstream switch if a MAC is seen on multiple switches
			if existing, exists := bindings[mac]; !exists || sw.UplinkNode == existing.switchID {
				bindings[mac] = switchPortBinding{
					switchID:   sw.ID,
					switchName: sw.Name,
					portNum:    p,
					portLabel:  fmt.Sprintf("Port %d", p),
				}
			}
		}
		nodes = append(nodes, nt)
	}

	// Recount final attached clients per switch
	countBySw := make(map[string]int)
	for _, b := range bindings {
		countBySw[b.switchID]++
	}
	for i := range nodes {
		nodes[i].ClientsCount = countBySw[nodes[i].ID]
	}
	return bindings, nodes
}
