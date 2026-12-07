// Package testcase reads the *.manual.yaml test cases shown in the manual
// run wizard (spec §8.7, §8.8; legacy: app/Data/ManualTest*.php,
// FetchManualTestContent, helpers.php validateManualTest).
//
// The schema is owned by tests-validator/validate-test-cases.js, which the
// tested repositories run in CI. This package only reads what the wizard
// shows and checks that the name matches the file name, like legacy.
package testcase

import (
	"errors"
	"fmt"
	"path"
	"strings"

	"go.yaml.in/yaml/v3"
)

// FileSuffix ends the file name of every manual test case.
const FileSuffix = ".manual.yaml"

// TestCase is one manual test case.
type TestCase struct {
	Name        string `json:"name"`
	Suite       string `json:"suite"`
	Description string `json:"description"`
	Steps       []Step `json:"steps"`

	problems []string // image list entries that were left out, for Warnings
}

// Step is what the tester does and what they should see.
type Step struct {
	Action       []string `json:"action"`
	ActionImages []Image  `json:"actionImages,omitempty"`
	Input        []Input  `json:"input,omitempty"` // in file order
	Result       []string `json:"result"`
	ResultImages []Image  `json:"resultImages,omitempty"`
}

// Image is a picture shown with a step's action or result. Path is the
// file in the repository as written in the test case: relative to the
// test case's directory, or to the repository root with a leading "/"
// (see ResolveImage). The YAML form is a path, or {path, caption} when the
// image needs a description.
type Image struct {
	Path    string `json:"path"`
	Caption string `json:"caption,omitempty"`
}

// ImageTypes maps the file extensions accepted in image lists to their
// content types.
var ImageTypes = map[string]string{
	".png":  "image/png",
	".jpg":  "image/jpeg",
	".jpeg": "image/jpeg",
	".gif":  "image/gif",
	".webp": "image/webp",
	".avif": "image/avif",
	".svg":  "image/svg+xml",
}

// ImageType is the content type of an image path, or "" when the path is
// not a supported image.
func ImageType(p string) string {
	return ImageTypes[strings.ToLower(path.Ext(p))]
}

// Input is a value the tester enters in a step. The usual form is
// `name: {description, value}`; a plain `name: value` is kept as Value with
// Plain set (legacy showed it without the copy button).
type Input struct {
	Name        string `json:"name"`
	Description string `json:"description,omitempty"`
	Value       string `json:"value,omitempty"`
	Plain       bool   `json:"plain,omitempty"`
}

// Parse reads a test case. It fails on YAML that is not a mapping or whose
// fields have the wrong shape; missing fields are left empty, since full
// validation is tests-validator's job.
func Parse(data []byte) (TestCase, error) {
	var root yaml.Node
	if err := yaml.Unmarshal(data, &root); err != nil {
		return TestCase{}, fmt.Errorf("test case: %w", err)
	}
	if root.Kind != yaml.DocumentNode || len(root.Content) == 0 {
		return TestCase{}, errors.New("test case: the file is empty")
	}
	var raw struct {
		Name        string `yaml:"name"`
		Suite       string `yaml:"suite"`
		Description string `yaml:"description"`
		Steps       []struct {
			Action       stringList `yaml:"action"`
			ActionImages yaml.Node  `yaml:"action_images"`
			Input        yaml.Node  `yaml:"input"`
			Result       stringList `yaml:"result"`
			ResultImages yaml.Node  `yaml:"result_images"`
		} `yaml:"steps"`
	}
	if root.Content[0].Kind != yaml.MappingNode {
		return TestCase{}, errors.New("test case: the file is not a YAML mapping")
	}
	if err := root.Content[0].Decode(&raw); err != nil {
		return TestCase{}, fmt.Errorf("test case: %w", err)
	}
	tc := TestCase{Name: raw.Name, Suite: raw.Suite, Description: raw.Description}
	for i, s := range raw.Steps {
		inputs, err := parseInputs(&s.Input)
		if err != nil {
			return TestCase{}, fmt.Errorf("test case: step %d: %w", i+1, err)
		}
		step := Step{Action: s.Action, Input: inputs, Result: s.Result}
		var problems []string
		for _, f := range []struct {
			key  string
			node *yaml.Node
			dst  *[]Image
		}{{"action_images", &s.ActionImages, &step.ActionImages}, {"result_images", &s.ResultImages, &step.ResultImages}} {
			imgs, p, err := parseImages(f.node)
			if err != nil {
				return TestCase{}, fmt.Errorf("test case: step %d: %s: %w", i+1, f.key, err)
			}
			*f.dst = imgs
			for _, msg := range p {
				problems = append(problems, fmt.Sprintf("Step %d, %s: %s", i+1, f.key, msg))
			}
		}
		tc.problems = append(tc.problems, problems...)
		tc.Steps = append(tc.Steps, step)
	}
	return tc, nil
}

// stringList is a list of strings that also accepts a single string.
type stringList []string

func (s *stringList) UnmarshalYAML(n *yaml.Node) error {
	if n.Kind == yaml.ScalarNode {
		if n.Tag == "!!null" {
			*s = nil
			return nil
		}
		*s = []string{n.Value}
		return nil
	}
	var list []string
	if err := n.Decode(&list); err != nil {
		return err
	}
	*s = list
	return nil
}

// parseInputs reads a step's input map, keeping the file's order.
func parseInputs(n *yaml.Node) ([]Input, error) {
	switch {
	case n.Kind == 0 || (n.Kind == yaml.ScalarNode && n.Tag == "!!null"):
		return nil, nil
	case n.Kind != yaml.MappingNode:
		return nil, fmt.Errorf("line %d: input must be a mapping", n.Line)
	}
	var out []Input
	for i := 0; i+1 < len(n.Content); i += 2 {
		key, val := n.Content[i], n.Content[i+1]
		in := Input{Name: key.Value}
		switch val.Kind {
		case yaml.MappingNode:
			var v struct {
				Description string `yaml:"description"`
				Value       string `yaml:"value"`
			}
			if err := val.Decode(&v); err != nil {
				return nil, fmt.Errorf("input %q: %w", key.Value, err)
			}
			in.Description, in.Value = v.Description, v.Value
		case yaml.ScalarNode:
			if val.Tag != "!!null" {
				in.Value = val.Value
			}
			in.Plain = true
		default:
			return nil, fmt.Errorf("line %d: input %q must be a value or {description, value}", val.Line, key.Value)
		}
		out = append(out, in)
	}
	return out, nil
}

// parseImages reads an image list: paths, or {path, caption} mappings. A
// single entry is accepted for a list. Entries that are not a supported
// image path, such as a description written in the list, are left out and
// described in problems, so the test can still be run; a list of the
// wrong shape is an error.
func parseImages(n *yaml.Node) (imgs []Image, problems []string, err error) {
	switch {
	case n.Kind == 0 || (n.Kind == yaml.ScalarNode && n.Tag == "!!null"):
		return nil, nil, nil
	case n.Kind == yaml.ScalarNode || n.Kind == yaml.MappingNode:
		n = &yaml.Node{Kind: yaml.SequenceNode, Content: []*yaml.Node{n}}
	case n.Kind != yaml.SequenceNode:
		return nil, nil, fmt.Errorf("line %d: must be a list of image paths", n.Line)
	}
	for _, e := range n.Content {
		var img Image
		switch e.Kind {
		case yaml.ScalarNode:
			img.Path = e.Value
		case yaml.MappingNode:
			var v struct {
				Path    string `yaml:"path"`
				Caption string `yaml:"caption"`
			}
			if err := e.Decode(&v); err != nil {
				return nil, nil, fmt.Errorf("line %d: %w", e.Line, err)
			}
			img = Image{Path: v.Path, Caption: v.Caption}
		default:
			return nil, nil, fmt.Errorf("line %d: an image must be a path or {path, caption}", e.Line)
		}
		img.Path = strings.TrimSpace(img.Path)
		switch {
		case img.Path == "":
			problems = append(problems, fmt.Sprintf("the image on line %d has no path.", e.Line))
		case strings.Contains(img.Path, "://"):
			problems = append(problems, fmt.Sprintf("“%s” is not a path in the repository.", img.Path))
		case ImageType(img.Path) == "":
			problems = append(problems, fmt.Sprintf("“%s” is not an image path (use caption for a description).", img.Path))
		default:
			imgs = append(imgs, img)
		}
	}
	return imgs, problems, nil
}

// ResolveImage is the repository path of an image of the test case at
// testPath: imgPath is relative to the test case's directory, or to the
// repository root when it starts with "/". It fails when the path leaves
// the repository or is not a supported image.
func ResolveImage(testPath, imgPath string) (string, bool) {
	p := strings.TrimLeft(imgPath, "/")
	if !strings.HasPrefix(imgPath, "/") {
		p = path.Dir(strings.Trim(testPath, "/")) + "/" + p
	}
	p = path.Clean(p)
	if p == "." || p == ".." || strings.HasPrefix(p, "../") || ImageType(p) == "" {
		return "", false
	}
	return p, true
}

// Warnings are problems the wizard shows above a test case without
// blocking the run (legacy: validateManualTest). fileName is the test's file
// name, e.g. login.manual.yaml.
func (tc TestCase) Warnings(fileName string) []string {
	var w []string
	if want := strings.TrimSuffix(fileName, FileSuffix); tc.Name != want {
		w = append(w, fmt.Sprintf("The name “%s” does not match the file name “%s”.", tc.Name, fileName))
	}
	return append(w, tc.problems...)
}
