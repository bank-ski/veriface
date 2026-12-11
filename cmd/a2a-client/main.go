// Package main is a small A2A client for the local OCR agent.
//
// It discovers the agent card, negotiates the transport automatically, sends an
// image plus prompt, and prints the recognized text.
package main

import (
	"context"
	"flag"
	"fmt"
	"log"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/a2aproject/a2a-go/v2/a2a"
	"github.com/a2aproject/a2a-go/v2/a2aclient"
	"github.com/a2aproject/a2a-go/v2/a2aclient/agentcard"
)

func main() {
	agentURL := flag.String("url", "http://127.0.0.1:8090", "A2A agent base URL (agent card is discovered from it)")
	imagePath := flag.String("image", "", "Path to a PNG/JPG/WEBP image")
	prompt := flag.String("prompt", "识别图片文字", "Prompt text (ignored by the ONNX pipeline; the image drives recognition)")
	stream := flag.Bool("stream", false, "Use the streaming (SSE) interface")
	timeout := flag.Duration("timeout", 3*time.Minute, "Overall request timeout")
	flag.Parse()

	if *imagePath == "" {
		log.Fatal("-image is required")
	}

	imgBytes, err := os.ReadFile(*imagePath)
	if err != nil {
		log.Fatalf("read image: %v", err)
	}
	mimeType := mimeTypeOf(*imagePath)

	ctx, cancel := context.WithTimeout(context.Background(), *timeout)
	defer cancel()

	httpClient := &http.Client{Timeout: *timeout}
	resolver := agentcard.NewResolver(httpClient)
	card, err := resolver.Resolve(ctx, strings.TrimRight(*agentURL, "/"))
	if err != nil {
		log.Fatalf("resolve agent card: %v", err)
	}
	fmt.Printf("Agent: %s (%s)\n", card.Name, card.Version)
	fmt.Printf("Skills: ")
	for i, s := range card.Skills {
		if i > 0 {
			fmt.Print(", ")
		}
		fmt.Print(s.ID)
	}
	fmt.Println()

	client, err := a2aclient.NewFromCard(ctx, card, a2aclient.WithJSONRPCTransport(httpClient))
	if err != nil {
		log.Fatalf("create a2a client: %v", err)
	}

	filePart := a2a.NewRawPart(imgBytes)
	filePart.MediaType = mimeType
	filePart.Filename = filepath.Base(*imagePath)

	req := &a2a.SendMessageRequest{
		Message: a2a.NewMessage(a2a.MessageRoleUser, a2a.NewTextPart(*prompt), filePart),
	}

	start := time.Now()
	if *stream {
		for ev, err := range client.SendStreamingMessage(ctx, req) {
			if err != nil {
				log.Fatalf("stream error: %v", err)
			}
			switch e := ev.(type) {
			case *a2a.Task:
				if e.Status.State == a2a.TaskStateCompleted {
					printArtifacts(e.Artifacts)
				}
			case *a2a.TaskStatusUpdateEvent:
				fmt.Printf("[status] %s\n", e.Status.State)
			case *a2a.TaskArtifactUpdateEvent:
				printArtifacts([]*a2a.Artifact{e.Artifact})
			}
		}
	} else {
		res, err := client.SendMessage(ctx, req)
		if err != nil {
			log.Fatalf("send message: %v", err)
		}
		switch v := res.(type) {
		case *a2a.Task:
			fmt.Printf("[status] %s\n", v.Status.State)
			printArtifacts(v.Artifacts)
		case *a2a.Message:
			printParts(v.Parts)
		}
	}
	fmt.Printf("[elapsed] %.2fs\n", time.Since(start).Seconds())
}

func printArtifacts(artifacts []*a2a.Artifact) {
	for _, art := range artifacts {
		printParts(art.Parts)
	}
}

func printParts(parts a2a.ContentParts) {
	for _, p := range parts {
		if text, ok := p.Content.(a2a.Text); ok {
			fmt.Println(string(text))
		}
	}
}

func mimeTypeOf(path string) string {
	switch strings.ToLower(filepath.Ext(path)) {
	case ".jpg", ".jpeg":
		return "image/jpeg"
	case ".png":
		return "image/png"
	case ".webp":
		return "image/webp"
	default:
		return "application/octet-stream"
	}
}
