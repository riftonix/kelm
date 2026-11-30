package kelm

import (
	"testing"
	"time"

	core "k8s.io/api/core/v1"
	"k8s.io/apimachinery/pkg/labels"
	"k8s.io/apimachinery/pkg/runtime"
	"k8s.io/client-go/kubernetes/fake"
)

const validPreHooks = `- name: cleanup
  image: example.com/cleanup:v1
  command: ["/cleanup"]
`

func hookedNamespace(name, envName, pre, post string) *core.Namespace {
	ns := makeNamespace(name, envName, "1h", "1.5", `[0.5]`, time.Now().UTC().Format(time.RFC3339), time.Now().Add(-time.Hour), "true")
	if pre != "" {
		ns.Annotations[hookAnnotationPrefix+"pre"] = pre
	}
	if post != "" {
		ns.Annotations[hookAnnotationPrefix+"post"] = post
	}
	return ns
}

func getHookTestEnvs(t *testing.T, objects ...runtime.Object) map[string]Env {
	t.Helper()
	resetHooksConfigEnv(t)
	t.Setenv("HOOKS_ENABLED", "true")
	t.Setenv("HOOKS_SERVICE_ACCOUNT_NAME", "hook-runner")
	envs, err := getEnvs(fake.NewSimpleClientset(objects...), labels.Set{"kelm.riftonix.io/managed": "true"})
	if err != nil {
		t.Fatalf("Expected no error, got %v", err)
	}
	return envs
}

func TestGetEnvsAssemblesHookPlan(t *testing.T) {
	orderedPre := `- name: first
  image: example.com/first:v1
  command: ["/first"]
  args: ["one"]
- name: second
  image: example.com/second:v1
  command: ["/second"]
`
	post := `- name: post
  image: example.com/post:v1
  command: ["/post"]
`
	envs := getHookTestEnvs(t,
		makeNamespace("ns1", "env1", "1h", "1.5", `[0.5]`, time.Now().UTC().Format(time.RFC3339), time.Now().Add(-time.Hour), "true"),
		hookedNamespace("ns2", "env1", orderedPre, post),
	)

	env, ok := envs["env1"]
	if !ok {
		t.Fatal("Expected env1 to be present")
	}
	if len(env.Namespaces) != 2 {
		t.Fatalf("Expected the whole group, got %v", env.Namespaces)
	}
	if env.Hooks == nil || len(env.Hooks.Pre) != 2 || len(env.Hooks.Post) != 1 {
		t.Fatalf("Unexpected hook plan: %+v", env.Hooks)
	}
	if env.Hooks.Pre[0].Name != "first" || env.Hooks.Pre[1].Name != "second" {
		t.Errorf("Expected declaration order to be preserved, got %+v", env.Hooks.Pre)
	}
	if env.Hooks.Pre[1].Args == nil || len(env.Hooks.Pre[1].Args) != 0 {
		t.Errorf("Expected omitted args to normalize to an empty slice, got %#v", env.Hooks.Pre[1].Args)
	}
}

func TestGetEnvsAcceptsIdenticalDeclarations(t *testing.T) {
	withEmptyArgs := `- name: cleanup
  image: example.com/cleanup:v1
  command: ["/cleanup"]
  args: []
`
	envs := getHookTestEnvs(t,
		hookedNamespace("ns1", "env1", validPreHooks, ""),
		hookedNamespace("ns2", "env1", withEmptyArgs, ""),
	)
	env, ok := envs["env1"]
	if !ok {
		t.Fatal("Expected identical declarations to be accepted")
	}
	if env.Hooks == nil || len(env.Hooks.Pre) != 1 {
		t.Fatalf("Expected one pre-removal phase, got %+v", env.Hooks)
	}
}

func TestGetEnvsRejectsInvalidGroupHooks(t *testing.T) {
	conflictingHooks := `- name: other
  image: example.com/other:v1
  command: ["/other"]
`
	duplicateNames := `- name: duplicate
  image: example.com/first:v1
  command: ["/first"]
- name: duplicate
  image: example.com/second:v1
  command: ["/second"]
`
	unknownField := `- name: cleanup
  image: example.com/cleanup:v1
  command: ["/cleanup"]
  serviceAccountName: annotation-controlled
`
	tests := []struct {
		name    string
		objects []runtime.Object
	}{
		{
			name: "duplicate step names",
			objects: []runtime.Object{
				hookedNamespace("ns1", "env1", duplicateNames, ""),
				makeNamespace("ns2", "env1", "1h", "1.5", `[0.5]`, time.Now().UTC().Format(time.RFC3339), time.Now().Add(-time.Hour), "true"),
			},
		},
		{
			name: "malformed YAML",
			objects: []runtime.Object{
				hookedNamespace("ns1", "env1", "- name: [", ""),
				makeNamespace("ns2", "env1", "1h", "1.5", `[0.5]`, time.Now().UTC().Format(time.RFC3339), time.Now().Add(-time.Hour), "true"),
			},
		},
		{
			name: "unknown field",
			objects: []runtime.Object{
				hookedNamespace("ns1", "env1", unknownField, ""),
				makeNamespace("ns2", "env1", "1h", "1.5", `[0.5]`, time.Now().UTC().Format(time.RFC3339), time.Now().Add(-time.Hour), "true"),
			},
		},
		{
			name: "conflicting members",
			objects: []runtime.Object{
				hookedNamespace("ns1", "env1", validPreHooks, ""),
				hookedNamespace("ns2", "env1", conflictingHooks, ""),
			},
		},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			objects := append(test.objects, makeNamespace("other", "other", "1h", "1.5", `[0.5]`, time.Now().UTC().Format(time.RFC3339), time.Now().Add(-time.Hour), "true"))
			envs := getHookTestEnvs(t, objects...)
			if _, ok := envs["env1"]; ok {
				t.Fatalf("Expected the entire invalid group to be blocked, got %+v", envs["env1"])
			}
			if _, ok := envs["other"]; !ok {
				t.Error("Expected an unrelated valid group to remain scheduled")
			}
		})
	}
}

func TestDecodeHookStepsRejectsInvalidPlans(t *testing.T) {
	tests := map[string]string{
		"empty annotation":   "",
		"empty list":         "[]",
		"missing name":       "- image: example.com/cleanup:v1\n  command: [\"/cleanup\"]\n",
		"missing image":      "- name: cleanup\n  command: [\"/cleanup\"]\n",
		"empty command":      "- name: cleanup\n  image: example.com/cleanup:v1\n  command: []\n",
		"multiple documents": validPreHooks + "---\n" + validPreHooks,
	}
	for name, value := range tests {
		t.Run(name, func(t *testing.T) {
			if _, err := decodeHookSteps(value); err == nil {
				t.Fatal("Expected an error")
			}
		})
	}
}

func TestGetEnvsRemovalRouting(t *testing.T) {
	t.Run("hooks are disabled by default", func(t *testing.T) {
		resetHooksConfigEnv(t)
		client := fake.NewSimpleClientset(
			hookedNamespace("hooked", "hooked", validPreHooks, ""),
			makeNamespace("ordinary", "ordinary", "1h", "1.5", `[0.5]`, time.Now().UTC().Format(time.RFC3339), time.Now().Add(-time.Hour), "true"),
		)
		envs, err := getEnvs(client, labels.Set{"kelm.riftonix.io/managed": "true"})
		if err != nil {
			t.Fatalf("Expected no error, got %v", err)
		}
		if _, ok := envs["hooked"]; ok {
			t.Error("Expected annotated group to be blocked while hooks are disabled")
		}
		if _, ok := envs["ordinary"]; !ok {
			t.Error("Expected ordinary group to remain scheduled")
		}
	})

	t.Run("hooked group containing kelm is blocked", func(t *testing.T) {
		envs := getHookTestEnvs(t,
			makeNamespace(kelmNamespace, "env1", "1h", "1.5", `[0.5]`, time.Now().UTC().Format(time.RFC3339), time.Now().Add(-time.Hour), "true"),
			hookedNamespace("member", "env1", validPreHooks, ""),
		)
		if _, ok := envs["env1"]; ok {
			t.Error("Expected the whole hooked group containing kelm to be blocked")
		}
	})

	t.Run("ordinary group excludes kelm", func(t *testing.T) {
		resetHooksConfigEnv(t)
		t.Setenv("HOOKS_ENABLED", "false")
		client := fake.NewSimpleClientset(
			makeNamespace(kelmNamespace, "env1", "1h", "1.5", `[0.5]`, time.Now().UTC().Format(time.RFC3339), time.Now().Add(-time.Hour), "true"),
			makeNamespace("member", "env1", "1h", "1.5", `[0.5]`, time.Now().UTC().Format(time.RFC3339), time.Now().Add(-time.Hour), "true"),
		)
		envs, err := getEnvs(client, labels.Set{"kelm.riftonix.io/managed": "true"})
		if err != nil {
			t.Fatalf("Expected no error, got %v", err)
		}
		env, ok := envs["env1"]
		if !ok {
			t.Fatal("Expected ordinary group to remain scheduled")
		}
		if len(env.Namespaces) != 1 || env.Namespaces[0] != "member" {
			t.Errorf("Expected only member to be removable, got %v", env.Namespaces)
		}
	})
}
