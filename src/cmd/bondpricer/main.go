// Command bondpricer is the CLI for the bond pricing engine.
//
//	bondpricer demo  [-examples F] [-out DIR] [-n N] [-seed S]   end-to-end run (what `make run` executes)
//	bondpricer price -in requests.json [-out results.json] [-workers N]
//	bondpricer gen   -n N [-seed S] [-out requests.json]
//	bondpricer bench [-n N] [-seed S] [-workers 1,2,4,8] [-out BENCHMARKS.md]
package main

import (
	"bytes"
	"encoding/json"
	"flag"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"

	"yubi-bond/src/bench"
	"yubi-bond/src/engine"
	"yubi-bond/src/gen"
)

func main() {
	if len(os.Args) < 2 {
		os.Args = append(os.Args, "demo")
	}
	var err error
	switch os.Args[1] {
	case "demo":
		err = cmdDemo(os.Args[2:])
	case "price":
		err = cmdPrice(os.Args[2:])
	case "gen":
		err = cmdGen(os.Args[2:])
	case "bench":
		err = cmdBench(os.Args[2:])
	case "-h", "--help", "help":
		fmt.Fprintln(os.Stderr, "usage: bondpricer {demo|price|gen|bench} [flags]")
	default:
		err = fmt.Errorf("unknown command %q (want demo|price|gen|bench)", os.Args[1])
	}
	if err != nil {
		fmt.Fprintln(os.Stderr, "error:", err)
		os.Exit(1)
	}
}

func readRequests(path string) ([]engine.Request, error) {
	var data []byte
	var err error
	if path == "-" {
		data, err = io.ReadAll(os.Stdin)
	} else {
		data, err = os.ReadFile(path)
	}
	if err != nil {
		return nil, err
	}
	data = bytes.TrimSpace(data)
	var reqs []engine.Request
	if len(data) > 0 && data[0] == '{' {
		var wrap struct {
			Requests []engine.Request `json:"requests"`
		}
		if err := json.Unmarshal(data, &wrap); err != nil {
			return nil, fmt.Errorf("parse %s: %w", path, err)
		}
		return wrap.Requests, nil
	}
	if err := json.Unmarshal(data, &reqs); err != nil {
		return nil, fmt.Errorf("parse %s: %w", path, err)
	}
	return reqs, nil
}

func writeJSON(path string, v any) error {
	var w io.Writer = os.Stdout
	if path != "" && path != "-" {
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			return err
		}
		f, err := os.Create(path)
		if err != nil {
			return err
		}
		defer f.Close()
		w = f
	}
	enc := json.NewEncoder(w)
	enc.SetIndent("", "  ")
	return enc.Encode(v)
}

func cmdPrice(args []string) error {
	fs := flag.NewFlagSet("price", flag.ContinueOnError)
	in := fs.String("in", "-", "requests JSON file ('-' = stdin)")
	out := fs.String("out", "-", "results JSON file ('-' = stdout)")
	workers := fs.Int("workers", runtime.NumCPU(), "worker goroutines")
	if err := fs.Parse(args); err != nil {
		return err
	}
	reqs, err := readRequests(*in)
	if err != nil {
		return err
	}
	return writeJSON(*out, engine.PriceBatch(reqs, *workers))
}

func cmdGen(args []string) error {
	fs := flag.NewFlagSet("gen", flag.ContinueOnError)
	n := fs.Int("n", 1000, "number of requests")
	seed := fs.Uint64("seed", 42, "RNG seed")
	out := fs.String("out", "-", "output file")
	if err := fs.Parse(args); err != nil {
		return err
	}
	return writeJSON(*out, gen.Requests(*n, *seed))
}

func parseWorkers(s string) ([]int, error) {
	var ws []int
	for _, p := range strings.Split(s, ",") {
		w, err := strconv.Atoi(strings.TrimSpace(p))
		if err != nil || w < 1 {
			return nil, fmt.Errorf("bad worker count %q", p)
		}
		ws = append(ws, w)
	}
	return ws, nil
}

func cmdBench(args []string) error {
	fs := flag.NewFlagSet("bench", flag.ContinueOnError)
	n := fs.Int("n", 50000, "number of generated bonds")
	seed := fs.Uint64("seed", 42, "RNG seed")
	workers := fs.String("workers", "1,2,4,8", "comma-separated worker counts")
	out := fs.String("out", "BENCHMARKS.md", "markdown output ('-' = stdout)")
	if err := fs.Parse(args); err != nil {
		return err
	}
	ws, err := parseWorkers(*workers)
	if err != nil {
		return err
	}
	rep, err := bench.Run(*n, *seed, ws)
	if err != nil {
		return err
	}
	md := rep.Markdown()
	if *out == "-" {
		fmt.Print(md)
	} else {
		if err := os.MkdirAll(filepath.Dir(*out), 0o755); err != nil {
			return err
		}
		if err := os.WriteFile(*out, []byte(md), 0o644); err != nil {
			return err
		}
		fmt.Print(md)
	}
	if !rep.Identical {
		return fmt.Errorf("determinism check failed")
	}
	for _, r := range rep.Rows {
		if r.Errors > 0 {
			return fmt.Errorf("%d pricing errors on generated workload (generator should only emit valid requests)", r.Errors)
		}
	}
	return nil
}

func cmdDemo(args []string) error {
	fs := flag.NewFlagSet("demo", flag.ContinueOnError)
	examples := fs.String("examples", "examples/sample_requests.json", "sample requests")
	outDir := fs.String("out", "out", "output directory")
	n := fs.Int("n", 50000, "bonds in the benchmark workload")
	seed := fs.Uint64("seed", 42, "RNG seed")
	if err := fs.Parse(args); err != nil {
		return err
	}
	fmt.Println("== 1/2  Pricing sample term sheets ==")
	reqs, err := readRequests(*examples)
	if err != nil {
		return err
	}
	res := engine.PriceBatch(reqs, runtime.NumCPU())
	if err := writeJSON(filepath.Join(*outDir, "results.json"), res); err != nil {
		return err
	}
	fmt.Printf("%-14s %-26s %12s %12s %10s %8s %8s\n", "id", "mode", "clean/100", "accrued", "yield", "modDur", "convex")
	for _, r := range res {
		switch {
		case r.Error != "":
			fmt.Printf("%-14s ERROR %s\n", r.ID, r.Error)
		case r.Valuation != nil:
			v := r.Valuation
			fmt.Printf("%-14s %-26s %12.6f %12.6f %9.4f%% %8.4f %8.3f\n", r.ID, r.Mode, v.CleanPer100, v.Accrued, v.Yield*100, v.Modified, v.Convexity)
		case r.Curve != nil:
			c := r.Curve
			fmt.Printf("%-14s %-26s %12.6f %12.6f z=%7.1fbp   dv01(z)=%.4f\n", r.ID, r.Mode, c.CleanPer100, c.Accrued, c.ZSpread*1e4, c.SpreadDV01)
		}
	}
	fmt.Printf("\nfull results written to %s\n\n", filepath.Join(*outDir, "results.json"))

	fmt.Println("== 2/2  Benchmark on seeded synthetic workload ==")
	return cmdBench([]string{"-n", strconv.Itoa(*n), "-seed", strconv.FormatUint(*seed, 10), "-out", filepath.Join(*outDir, "BENCHMARKS.md")})
}
