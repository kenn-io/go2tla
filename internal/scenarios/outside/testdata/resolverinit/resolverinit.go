// Package resolverinit changes net.DefaultResolver while it initializes.
package resolverinit

import "net"

func init() { net.DefaultResolver.PreferGo = true }

type box struct{ goResolver bool }

func fresh() *box { return &box{} }

func preferred(b *box) { b.goResolver = net.DefaultResolver.PreferGo }
