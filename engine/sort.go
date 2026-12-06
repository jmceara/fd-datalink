package engine

import "sort"

func sortGround(g []GroundStation) {
	sort.Slice(g, func(i, j int) bool {
		if !g[i].LastSeen.Equal(g[j].LastSeen) {
			return g[i].LastSeen.After(g[j].LastSeen)
		}
		return g[i].Address < g[j].Address
	})
}

func sortChannels(c []ChannelStatus) {
	sort.Slice(c, func(i, j int) bool { return c[i].ID < c[j].ID })
}
