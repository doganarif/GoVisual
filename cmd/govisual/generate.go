package main

import (
	"bytes"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"go/format"
	"go/token"
	"io"
	"net/http"
	"os"

	"github.com/doganarif/govisual/v3/review"
)

// generate writes a test for an existing factory. Never infer the expected
// result from a failed capture, import arbitrary paths or interpolate code.
func generate(args []string, out, diagnostics io.Writer) error {
	fs := flag.NewFlagSet("test", flag.ContinueOnError)
	fs.SetOutput(diagnostics)
	pkg := fs.String("package", "main", "application package")
	factory := fs.String("factory", "newHandler", "func(*http.Client) http.Handler in that package")
	if err := fs.Parse(args); err != nil {
		return err
	}
	if fs.NArg() != 1 || !token.IsIdentifier(*pkg) || !token.IsIdentifier(*factory) || *pkg == "_" || *factory == "_" {
		return errors.New("expected a package name, factory identifier and one reviewed JSON fixture")
	}
	f, err := os.Open(fs.Arg(0))
	if err != nil {
		return err
	}
	defer f.Close()
	data, err := io.ReadAll(io.LimitReader(f, (8<<20)+1))
	if err != nil || len(data) > 8<<20 {
		return errors.New("cannot read fixture or exceeds 8 MiB")
	}
	var c review.Case
	dec := json.NewDecoder(bytes.NewReader(data))
	dec.DisallowUnknownFields()
	if err := dec.Decode(&c); err != nil {
		return err
	}
	if dec.Decode(new(any)) != io.EOF {
		return errors.New("expected exactly one fixture")
	}
	s := review.Suite{Variants: []review.Variant{{Name: "local", New: func(*http.Client) http.Handler { return nil }}}, Cases: []review.Case{c}}
	if err := s.Validate(); err != nil {
		return fmt.Errorf("review the fixture and set want.status and want.writes: %w", err)
	}
	literal, err := json.Marshal(c)
	if err != nil {
		return err
	}
	src := fmt.Sprintf(`package %s

import (
 "encoding/json"
 "testing"

 "github.com/doganarif/govisual/v3/review"
)

func TestGoVisualScenario(t *testing.T) {
 var scenario review.Case
 if err:=json.Unmarshal([]byte(%q),&scenario);err!=nil{t.Fatal(err)}
 suite:=review.Suite{Variants:[]review.Variant{{Name:"local",New:%s}},Cases:[]review.Case{scenario}}
 report,err:=suite.Run(t.Context(),review.Query{})
 if err!=nil{t.Fatal(err)}
 if !report.Passed(){t.Fatal(report.Markdown())}
}
`, *pkg, string(literal), *factory)
	formatted, err := format.Source([]byte(src))
	if err != nil {
		return err
	}
	_, err = out.Write(formatted)
	return err
}
