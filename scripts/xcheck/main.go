// Command xcheck dumps engine internals as JSON so scripts/xcheck/compare_quantlib.py can
// cross-check them against QuantLib.
//
//	xcheck schedule   < term_sheets.json   -> cash-flow schedules
//	xcheck daycount   < pairs.json         -> year fractions / day counts
//	xcheck curve      < curves.json        -> discount factors at given times
package main

import (
	"encoding/json"
	"fmt"
	"os"

	"yubi-bond/src/bond"
	"yubi-bond/src/curve"
	"yubi-bond/src/date"
	"yubi-bond/src/daycount"
)

type pair struct {
	Conv  string    `json:"conv"`
	Start date.Date `json:"start"`
	End   date.Date `json:"end"`
}

func main() {
	if len(os.Args) < 2 {
		fmt.Fprintln(os.Stderr, "usage: xcheck {schedule|daycount} < input.json")
		os.Exit(2)
	}
	dec := json.NewDecoder(os.Stdin)
	enc := json.NewEncoder(os.Stdout)
	switch os.Args[1] {
	case "schedule":
		var in []bond.TermSheet
		if err := dec.Decode(&in); err != nil {
			fmt.Fprintln(os.Stderr, err)
			os.Exit(1)
		}
		out := make([]any, len(in))
		for i, ts := range in {
			b, err := bond.Compile(ts)
			if err != nil {
				out[i] = map[string]string{"error": err.Error()}
				continue
			}
			out[i] = b.Cashflows()
		}
		enc.Encode(out)
	case "curve":
		var in []struct {
			Interp string        `json:"interp"`
			Points []curve.Point `json:"points"`
			Times  []float64     `json:"times"`
		}
		if err := dec.Decode(&in); err != nil {
			fmt.Fprintln(os.Stderr, err)
			os.Exit(1)
		}
		out := make([][]float64, len(in))
		for i, c := range in {
			cv, err := curve.New(c.Points, curve.Interp(c.Interp))
			if err != nil {
				fmt.Fprintln(os.Stderr, err)
				os.Exit(1)
			}
			for _, t := range c.Times {
				out[i] = append(out[i], cv.DF(t))
			}
		}
		enc.Encode(out)
	case "daycount":
		var in []pair
		if err := dec.Decode(&in); err != nil {
			fmt.Fprintln(os.Stderr, err)
			os.Exit(1)
		}
		out := make([]float64, len(in))
		for i, p := range in {
			c, _ := daycount.Parse(p.Conv)
			v, err := daycount.YearFraction(c, p.Start, p.End, nil)
			if err != nil {
				v = -1
			}
			out[i] = v
		}
		enc.Encode(out)
	}
}
