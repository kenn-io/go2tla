// Package resolvercopy changes net.DefaultResolver through a copy of the
// pointer while it initializes.
package resolvercopy

import "net"

func init() {
	r := net.DefaultResolver
	r.PreferGo = true
}

type box struct{ goResolver bool }

func fresh() *box { return &box{} }

func preferred(b *box) { b.goResolver = net.DefaultResolver.PreferGo }
