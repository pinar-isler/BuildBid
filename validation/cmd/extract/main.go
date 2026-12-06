package main

import (
	"context"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"net/http"
	"os"
	"path/filepath"
	"strings"

	"github.com/pinar-isler/BuildBid/validation/extraction"
	"github.com/pinar-isler/BuildBid/validation/extraction/providers"
)

const usage = "Usage: extract DOCUMENT --kind quotation|title_deed [--provider mock|gemini|openai] [--fallback-provider gemini|openai] [--model NAME] [--mock-response PATH] [--repo-root PATH]"

type options struct {
	input            string
	kind             string
	provider         string
	fallbackProvider string
	model            string
	response         string
	repoRoot         string
	explicit         bool
	inputPresent     bool
}

func main() {
	os.Exit(run(context.Background(), os.Args[1:], os.Stdout, os.Stderr))
}

func run(ctx context.Context, args []string, stdout, stderr io.Writer) int {
	opt, help, err := parseArgs(args)
	if err != nil {
		fmt.Fprintln(stderr, usage)
		fmt.Fprintln(stderr, err)
		return 2
	}
	if help {
		fmt.Fprintln(stdout, usage)
		return 0
	}
	root := opt.repoRoot
	if root == "" {
		root, err = findRepoRoot()
		if err != nil {
			fmt.Fprintln(stderr, "Run from the BuildBid checkout or supply --repo-root.")
			return 2
		}
	}
	loadDotEnvIfPresent(root)

	schemasFS := os.DirFS(filepath.Join(root, "Schemas"))
	validators, err := extraction.LoadValidators(schemasFS)
	if err != nil {
		fmt.Fprintln(stderr, "The local canonical extraction schemas could not be loaded.")
		return 2
	}

	provider, err := buildProvider(opt, root, schemasFS)
	if err != nil {
		fmt.Fprintln(stderr, err)
		return 2
	}

	pipeline, err := extraction.NewPipeline(provider, validators, 25*1024*1024)
	if err != nil {
		fmt.Fprintln(stderr, "The local extraction pipeline could not be initialized.")
		return 2
	}
	result := pipeline.Run(ctx, opt.input, extraction.Kind(opt.kind))
	encoded, err := result.MarshalJSON()
	if err != nil {
		fmt.Fprintln(stderr, "The extraction result could not be encoded.")
		return 2
	}
	if _, err := fmt.Fprintln(stdout, string(encoded)); err != nil {
		fmt.Fprintln(stderr, "The extraction result could not be written.")
		return 2
	}
	switch result.Status {
	case extraction.Complete:
		return 0
	case extraction.NeedsReview:
		return 1
	default:
		return 2
	}
}

func loadDotEnvIfPresent(root string) {
	for _, p := range []string{".env", filepath.Join(root, ".env"), filepath.Join(root, "backend", ".env")} {
		data, err := os.ReadFile(p)
		if err != nil {
			continue
		}
		for _, line := range strings.Split(string(data), "\n") {
			line = strings.TrimSpace(line)
			if line == "" || strings.HasPrefix(line, "#") {
				continue
			}
			k, v, ok := strings.Cut(line, "=")
			if !ok {
				continue
			}
			k = strings.TrimSpace(k)
			v = strings.Trim(strings.TrimSpace(v), `"'`)
			if k != "" && os.Getenv(k) == "" {
				_ = os.Setenv(k, v)
			}
		}
		return
	}
}

func buildProvider(opt options, root string, schemasFS fs.FS) (extraction.Provider, error) {
	mode := strings.ToLower(strings.TrimSpace(opt.provider))
	if mode == "" {
		mode = "mock"
	}

	if mode == "mock" {
		if opt.explicit {
			return extraction.MockResponseProvider{Path: opt.response}, nil
		}
		p, err := extraction.NewMockProvider(os.DirFS(filepath.Join(root, "validation", "corpus", "v1")))
		if err != nil {
			return nil, errors.New("The local extraction replay corpus could not be loaded.")
		}
		return p, nil
	}

	primary, err := makeLiveProvider(mode, opt.model, schemasFS)
	if err != nil {
		return nil, err
	}

	fbMode := strings.ToLower(strings.TrimSpace(opt.fallbackProvider))
	if fbMode == "" {
		return primary, nil
	}
	secondary, err := makeLiveProvider(fbMode, "", schemasFS)
	if err != nil {
		return nil, err
	}
	return providers.FallbackProvider{Primary: primary, Secondary: secondary}, nil
}

func makeLiveProvider(name, model string, schemasFS fs.FS) (extraction.Provider, error) {
	opts := providers.Options{
		Model:     model,
		LookupEnv: os.LookupEnv,
	}
	switch name {
	case "gemini":
		if strings.TrimSpace(os.Getenv("GEMINI_API_KEY")) == "" && strings.TrimSpace(os.Getenv("GOOGLE_API_KEY")) == "" {
			return nil, errors.New("GEMINI_API_KEY or GOOGLE_API_KEY must be set for --provider gemini")
		}
		return providers.NewGeminiProvider(http.DefaultTransport, schemasFS, opts)
	case "openai":
		if strings.TrimSpace(os.Getenv("OPENAI_API_KEY")) == "" {
			return nil, errors.New("OPENAI_API_KEY must be set for --provider openai")
		}
		return providers.NewOpenAIProvider(http.DefaultTransport, schemasFS, opts)
	default:
		return nil, fmt.Errorf("unsupported provider %q (use mock, gemini, or openai)", name)
	}
}

func parseArgs(args []string) (options, bool, error) {
	var opt options
	flags := map[string]*string{
		"--kind":              &opt.kind,
		"--provider":          &opt.provider,
		"--fallback-provider": &opt.fallbackProvider,
		"--model":             &opt.model,
		"--mock-response":     &opt.response,
		"--repo-root":         &opt.repoRoot,
	}
	positionalOnly := false
	for i := 0; i < len(args); i++ {
		arg := args[i]
		if !positionalOnly {
			switch arg {
			case "-h", "--help":
				return opt, true, nil
			case "--":
				positionalOnly = true
				continue
			}
			if arg != "-" && strings.HasPrefix(arg, "-") {
				flag, value, inline := strings.Cut(arg, "=")
				target, ok := flags[flag]
				if !ok {
					return opt, false, errors.New("unknown option")
				}
				if !inline {
					if i+1 >= len(args) || (args[i+1] != "-" && strings.HasPrefix(args[i+1], "-")) {
						return opt, false, fmt.Errorf("%s requires a value", flag)
					}
					i++
					value = args[i]
				}
				*target = value
				opt.explicit = opt.explicit || flag == "--mock-response"
				continue
			}
		}
		if opt.inputPresent {
			return opt, false, errors.New("expected one document path")
		}
		opt.input, opt.inputPresent = arg, true
	}
	if !opt.inputPresent || !extraction.Kind(opt.kind).Supported() {
		return opt, false, errors.New("a document path and --kind quotation or title_deed are required")
	}
	return opt, false, nil
}

func findRepoRoot() (string, error) {
	dir, err := os.Getwd()
	if err != nil {
		return "", err
	}
	for {
		info, err := os.Stat(filepath.Join(dir, "Schemas", "Vendor_Quotation_Schema"))
		if err == nil && info.Mode().IsRegular() {
			return dir, nil
		}
		parent := filepath.Dir(dir)
		if parent == dir {
			return "", errors.New("could not find the BuildBid checkout")
		}
		dir = parent
	}
}