//go:build darwin

package main

import "testing"

func TestOpenScriptCarriesTheKeyAsData(t *testing.T) {
	want := `window.dispatchEvent(new CustomEvent("kontor:open", { detail: "task:\"\u003c/script\u003e" }))`
	if got := openScript(`task:"</script>`); got != want {
		t.Errorf("got %s", got)
	}
}
