package client

func Read() int { return 1 }
func New() *int { return new(int) }

type Item struct{ N int }
