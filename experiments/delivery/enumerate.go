package main

import (
	"fmt"
	"strings"
)

type node struct {
	state      State
	deliveries int
}

func main() {
	nodes := []node{{}}
	id := map[node]int{nodes[0]: 1}
	var edges []string
	for i := 0; i < len(nodes); i++ {
		n := nodes[i]
		if n.deliveries == 2 {
			continue
		}
		for k := range 2 {
			next := node{Deliver(n.state, k), n.deliveries + 1}
			dest, ok := id[next]
			if !ok {
				nodes = append(nodes, next)
				dest = len(nodes)
				id[next] = dest
			}
			edges = append(edges, fmt.Sprintf("<<%d,%d,%d>>", i+1, k, dest))
		}
	}
	var states []string
	for _, n := range nodes {
		var seen []string
		for k, present := range n.state.Seen {
			if present {
				seen = append(seen, fmt.Sprint(k))
			}
		}
		states = append(states, fmt.Sprintf("[seen |-> {%s}, charges |-> %d]", strings.Join(seen, ","), n.state.Charges))
	}
	fmt.Println("---- MODULE Graph ----")
	fmt.Printf("States == <<%s>>\n", strings.Join(states, ","))
	fmt.Printf("Edges == {%s}\n", strings.Join(edges, ","))
	fmt.Println("====")
}
