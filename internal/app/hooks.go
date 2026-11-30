package kelm

import (
	"errors"
	"fmt"
	"io"
	"slices"
	"strings"

	"go.yaml.in/yaml/v4"
)

const hookAnnotationPrefix = "kelm.riftonix.io/hooks."

type HookStep struct {
	Name    string   `yaml:"name"`
	Image   string   `yaml:"image"`
	Command []string `yaml:"command"`
	Args    []string `yaml:"args"`
}

type HookPlan struct {
	Pre  []HookStep
	Post []HookStep
}

type hookDeclaration struct {
	namespace string
	phase     string
	value     string
}

func decodeHookPlan(declarations []hookDeclaration) (*HookPlan, error) {
	if len(declarations) == 0 {
		return nil, nil
	}

	plan := &HookPlan{}
	decodedPhases := make(map[string][]HookStep)
	declarationSources := make(map[string]string)
	for _, declaration := range declarations {
		steps, err := decodeHookSteps(declaration.value)
		if err != nil {
			return nil, fmt.Errorf(
				"namespace %q annotation %q: %w",
				declaration.namespace,
				hookAnnotationPrefix+declaration.phase,
				err,
			)
		}
		if existing, ok := decodedPhases[declaration.phase]; ok {
			if !equalHookSteps(existing, steps) {
				return nil, fmt.Errorf(
					"namespace %q annotation %q conflicts with namespace %q",
					declaration.namespace,
					hookAnnotationPrefix+declaration.phase,
					declarationSources[declaration.phase],
				)
			}
			continue
		}

		decodedPhases[declaration.phase] = steps
		declarationSources[declaration.phase] = declaration.namespace
		switch declaration.phase {
		case "pre":
			plan.Pre = steps
		case "post":
			plan.Post = steps
		default:
			return nil, fmt.Errorf("unsupported hook phase %q", declaration.phase)
		}
	}
	return plan, nil
}

func decodeHookSteps(value string) ([]HookStep, error) {
	decoder := yaml.NewDecoder(strings.NewReader(value))
	decoder.KnownFields(true)

	var steps []HookStep
	if err := decoder.Decode(&steps); err != nil {
		if errors.Is(err, io.EOF) {
			return nil, errors.New("must contain a nonempty YAML list")
		}
		return nil, fmt.Errorf("invalid YAML: %w", err)
	}
	var extraDocument any
	if err := decoder.Decode(&extraDocument); err != io.EOF {
		if err != nil {
			return nil, fmt.Errorf("invalid trailing YAML document: %w", err)
		}
		return nil, errors.New("must contain exactly one YAML document")
	}
	if len(steps) == 0 {
		return nil, errors.New("must contain a nonempty YAML list")
	}

	names := make(map[string]struct{}, len(steps))
	for i := range steps {
		step := &steps[i]
		if step.Name == "" {
			return nil, fmt.Errorf("step %d has an empty name", i+1)
		}
		if _, exists := names[step.Name]; exists {
			return nil, fmt.Errorf("duplicate step name %q", step.Name)
		}
		names[step.Name] = struct{}{}
		if step.Image == "" {
			return nil, fmt.Errorf("step %q has an empty image", step.Name)
		}
		if len(step.Command) == 0 {
			return nil, fmt.Errorf("step %q has an empty command", step.Name)
		}
		if step.Args == nil {
			step.Args = []string{}
		}
	}
	return steps, nil
}

func equalHookSteps(left, right []HookStep) bool {
	return slices.EqualFunc(left, right, func(leftStep, rightStep HookStep) bool {
		return leftStep.Name == rightStep.Name &&
			leftStep.Image == rightStep.Image &&
			slices.Equal(leftStep.Command, rightStep.Command) &&
			slices.Equal(leftStep.Args, rightStep.Args)
	})
}
