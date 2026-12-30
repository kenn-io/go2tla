package main

func worker(committed, acknowledged chan struct{}) {
	close(committed)
	close(acknowledged)
}

func main() {
	committed := make(chan struct{})
	acknowledged := make(chan struct{})
	go worker(committed, acknowledged)
	<-acknowledged
	<-committed
}
