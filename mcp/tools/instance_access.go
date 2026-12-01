package tools

import (
	"context"
	"fmt"
)

type instanceAccess struct {
	WindowDays int     `json:"window_days"`
	Available  bool    `json:"available"`
	Since      *string `json:"since"`
	Until      *string `json:"until"`
	Sources    []struct {
		IP        string  `json:"ip"`
		Port      int     `json:"port"`
		Service   string  `json:"service"`
		Count     int     `json:"count"`
		FirstSeen string  `json:"first_seen"`
		LastSeen  string  `json:"last_seen"`
		Country   *string `json:"country"`
		Network   *string `json:"network"`
	} `json:"sources"`
}

func init() {
	add(Spec{
		Name: "get_instance_access", Title: "Get who connected to an instance",
		Description: "Who connected to an instance's SSH (port 22) and RDP (port 3389) ports over the last seven days: one row per source address and port, the most frequent first (at most 200), with the connection count, first and last seen, and the address's country and network when known. Recorded from connection metadata on the host (addresses, ports and counts), never what a connection carried. available is false where these records are not collected. Unfamiliar addresses with many connections are worth pointing out: the user can restrict the port to their own addresses with a security group or firewall rule.",
		Risk:        Read, Idempotent: true,
		Routes: []string{"GET /instances/{instance_id}/access"},
	}, func(ctx context.Context, c *Call, in instanceInput) (*Result, error) {
		if err := checkIDs("instance_id", in.InstanceID); err != nil {
			return nil, err
		}
		var acc instanceAccess
		if err := c.Client.Do(ctx, "GET", "/instances/"+in.InstanceID+"/access", nil, nil, &acc); err != nil {
			return nil, err
		}
		if !acc.Available {
			return ok(fmt.Sprintf("Access records are not collected for instance %s's host yet.", in.InstanceID), acc)
		}
		if len(acc.Sources) == 0 {
			return ok(fmt.Sprintf("No SSH or RDP connections to instance %s were recorded in the last %s.", in.InstanceID, plural(acc.WindowDays, "day", "days")), acc)
		}
		addresses := map[string]bool{}
		ssh, rdp := 0, 0
		for _, s := range acc.Sources {
			addresses[s.IP] = true
			switch s.Service {
			case "ssh":
				ssh += s.Count
			case "rdp":
				rdp += s.Count
			}
		}
		return ok(fmt.Sprintf("Over the last %s, %s connected to instance %s: %s to SSH and %s to RDP.",
			plural(acc.WindowDays, "day", "days"), plural(len(addresses), "address", "addresses"), in.InstanceID,
			plural(ssh, "connection", "connections"), plural(rdp, "connection", "connections")), acc)
	})
}
