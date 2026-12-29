package main

import (
	"context"
	"fmt"
	"net/http"
	"regexp"

	garage "git.deuxfleurs.fr/garage-sdk/garage-admin-sdk-golang"
	"github.com/hashicorp/terraform-plugin-sdk/v2/diag"
	"github.com/hashicorp/terraform-plugin-sdk/v2/helper/schema"
	"github.com/hashicorp/terraform-plugin-sdk/v2/helper/validation"
)

// nodeIDRegex matches a full node ID, as the Garage admin API gives it.
var nodeIDRegex = regexp.MustCompile(`^[0-9a-f]{64}$`)

func dataSourceGarageNode() *schema.Resource {
	return &schema.Resource{
		Description: "Reads a node of the Garage cluster, by default the node that serves the admin API.",
		ReadContext: dataSourceGarageNodeRead,
		Schema: map[string]*schema.Schema{
			"id": {
				Type:     schema.TypeString,
				Optional: true,
				Computed: true,
				ValidateFunc: validation.StringMatch(
					nodeIDRegex,
					"must be 64 lowercase hexadecimal characters",
				),
				Description: "Node ID (64 lowercase hexadecimal characters). Defaults to the ID of the node that serves the admin API.",
			},
			"hostname": {
				Type:        schema.TypeString,
				Computed:    true,
				Description: "Hostname of the node",
			},
			"address": {
				Type:        schema.TypeString,
				Computed:    true,
				Description: "RPC address of the node",
			},
			"garage_version": {
				Type:        schema.TypeString,
				Computed:    true,
				Description: "Garage version of the node",
			},
			"is_up": {
				Type:        schema.TypeBool,
				Computed:    true,
				Description: "Whether the node is connected to the cluster",
			},
			"draining": {
				Type:        schema.TypeBool,
				Computed:    true,
				Description: "Whether the node has no role in the newest layout, but still holds data of an older layout version",
			},
			"zone": {
				Type:        schema.TypeString,
				Computed:    true,
				Description: "Zone of the node in the current layout. Empty if the node has no role.",
			},
			"capacity": {
				Type:        schema.TypeString,
				Computed:    true,
				Description: "Storage capacity of the node in the current layout. Empty for a gateway node or a node without a role.",
			},
			"tags": {
				Type:        schema.TypeList,
				Computed:    true,
				Elem:        &schema.Schema{Type: schema.TypeString},
				Description: "Tags of the node in the current layout",
			},
		},
	}
}

func dataSourceGarageNodeRead(ctx context.Context, d *schema.ResourceData, m interface{}) diag.Diagnostics {
	client := m.(*GarageClient)

	nodeID := d.Get("id").(string)
	if nodeID == "" {
		id, err := garageSelfNodeID(ctx, client)
		if err != nil {
			return diag.FromErr(err)
		}
		nodeID = id
	}

	// Project only the fields we use: the SDK rejects new status fields such as resyncQueueLen.
	var status struct {
		Nodes []struct {
			ID            string                   `json:"id"`
			Hostname      string                   `json:"hostname"`
			Addr          string                   `json:"addr"`
			GarageVersion string                   `json:"garageVersion"`
			IsUp          *bool                    `json:"isUp"`
			Draining      *bool                    `json:"draining"`
			Role          *garage.NodeAssignedRole `json:"role"`
		} `json:"nodes"`
	}
	if err := client.adminJSON(ctx, http.MethodGet, "GetClusterStatus", nil, &status); err != nil {
		return diag.FromErr(fmt.Errorf("failed to get cluster status: %w", err))
	}
	if status.Nodes == nil {
		return diag.Errorf("failed to get cluster status: missing nodes")
	}

	for _, node := range status.Nodes {
		if node.ID == "" || node.IsUp == nil || node.Draining == nil {
			return diag.Errorf("failed to get cluster status: node requires id, isUp and draining")
		}
		if node.ID != nodeID {
			continue
		}

		d.SetId(node.ID)
		if err := d.Set("hostname", node.Hostname); err != nil {
			return diag.FromErr(err)
		}
		if err := d.Set("address", node.Addr); err != nil {
			return diag.FromErr(err)
		}
		if err := d.Set("garage_version", node.GarageVersion); err != nil {
			return diag.FromErr(err)
		}
		if err := d.Set("is_up", *node.IsUp); err != nil {
			return diag.FromErr(err)
		}
		if err := d.Set("draining", *node.Draining); err != nil {
			return diag.FromErr(err)
		}

		zone, capacity, tags := "", "", []string{}
		if role := node.Role; role != nil {
			zone = role.GetZone()
			if c, ok := role.GetCapacityOk(); ok && c != nil {
				capacity = formatCapacityExact(*c)
			}
			tags = role.GetTags()
		}
		if err := d.Set("zone", zone); err != nil {
			return diag.FromErr(err)
		}
		if err := d.Set("capacity", capacity); err != nil {
			return diag.FromErr(err)
		}
		if err := d.Set("tags", tags); err != nil {
			return diag.FromErr(err)
		}

		return nil
	}

	return diag.Errorf("node %q not found in the cluster", nodeID)
}

// garageSelfNodeID returns the ID of the node that serves the admin API.
func garageSelfNodeID(ctx context.Context, client *GarageClient) (string, error) {
	var info struct {
		Success map[string]struct {
			NodeID string `json:"nodeId"`
		} `json:"success"`
		Error map[string]string `json:"error"`
	}
	if err := client.adminJSON(ctx, http.MethodGet, "GetNodeInfo?node=self", nil, &info); err != nil {
		return "", fmt.Errorf("failed to get node info: %w", err)
	}
	if info.Success == nil || info.Error == nil {
		return "", fmt.Errorf("failed to get node info: missing success or error map")
	}
	if len(info.Success) > 1 {
		return "", fmt.Errorf("expected one node for \"self\", got %d", len(info.Success))
	}
	for _, node := range info.Success {
		if node.NodeID == "" {
			return "", fmt.Errorf("failed to get node info: missing nodeId")
		}
		return node.NodeID, nil
	}
	for id, msg := range info.Error {
		return "", fmt.Errorf("failed to get node info of %s: %s", id, msg)
	}
	return "", fmt.Errorf("failed to get node info: empty response")
}
