package kelm

import (
	"testing"

	"k8s.io/client-go/kubernetes/fake"
	k8stesting "k8s.io/client-go/testing"
)

// Temp empty tests. It's too hard to create unit tests for these functions
func TestInitDummy(t *testing.T) {
	// Always success
}

func TestWatchDummy(t *testing.T) {
	// Always success
}

func TestMakeDeleteCallbackUsesOrdinaryNamespaceDeletion(t *testing.T) {
	client := fake.NewSimpleClientset()
	env := Env{Name: "legacy", Namespaces: []string{"legacy-ns"}}
	var countdowns []CountdownCancel

	makeDeleteCallback(client, &countdowns, env)(env.Namespaces)

	actions := client.Actions()
	if len(actions) != 1 {
		t.Fatalf("Expected only one namespace deletion, got %+v", actions)
	}
	deleteAction, ok := actions[0].(k8stesting.DeleteAction)
	if !ok || deleteAction.GetName() != "legacy-ns" || actions[0].GetResource().Resource != "namespaces" {
		t.Errorf("Expected an ordinary namespace deletion, got %+v", actions[0])
	}
}
