package dsh

import (
	"slices"
	"testing"
)

func TestProviderMCPTemplateOwnership(t *testing.T) {
	const id = "custom-bay-light"
	ref := providerRef(id)
	token := "${credential:" + ref + "}"
	for _, tc := range []struct {
		name, layer string
		server      object
	}{
		{"header", "value", object{
			"transport": "streamable-http", "url": "https://fixture.example/mcp",
			"headers": object{"X-Example": "prefix ${credential:OTHER} " + token + " suffix"},
		}},
		{"disabled URL", "user", object{
			"transport": "streamable-http", "enabled": false, "url": "https://fixture.example/" + token + "/mcp",
		}},
		{"inherited argument", "base", object{
			"transport": "stdio", "command": "fixture", "args": []string{"placeholder", token},
		}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			h := newProviderHost(t)
			h.namespaces = append(h.namespaces, object{
				"ns": mcpNamespace, tc.layer: object{"servers": object{"fixture": tc.server}},
			})
			c := profileClient(t, h.call)
			ctx := t.Context()
			created, err := c.CreateProvider(ctx, 3, exampleProvider())
			if err != nil || created.CreatedID != id+"-2" || slices.Contains(h.described, ref) {
				t.Fatal("creation must skip the reference reserved by MCP", err)
			}

			// An existing provider may already share the reference.
			h.add(id, testRoute(id))
			h.keys[ref] = providerCredential{configured: true, writable: true}
			if _, err := c.SetProviderKey(ctx, created.Revision, id, "fixture"); err != errProviderConflict {
				t.Fatal("shared reference was editable", err)
			}
			if _, err := c.RemoveProviderKey(ctx, created.Revision, id); err != errProviderConflict {
				t.Fatal("shared reference was removable", err)
			}
			if len(h.writes) != 1 || slices.Contains(h.described, ref) {
				t.Fatal("touched another consumer's credential")
			}
		})
	}
}

func TestProviderTemplateSyntax(t *testing.T) {
	ref := providerRef("custom-bay-light")
	p := providerCatalog{reserved: map[string]bool{}}
	for _, text := range []string{
		"message " + ref, "${" + ref + "}", "${credential: " + ref + "}",
		"${CREDENTIAL:" + ref + "}", "${credential:" + ref,
	} {
		p.reserve(text, "")
	}
	if p.reserved[ref] {
		t.Fatal("ordinary text should not reserve an MCP credential")
	}
}
