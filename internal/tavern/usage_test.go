package tavern

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"slices"
	"testing"
)

func migrateUsage(t *testing.T, source string) *Library {
	t.Helper()
	l := &Library{dir: t.TempDir()}
	p, err := l.Preview(t.Context(), source)
	if err != nil {
		t.Fatal(err)
	}
	if err = l.Confirm(t.Context(), p.ID); err != nil {
		t.Fatal(err)
	}
	return &Library{dir: l.dir}
}

func TestPathUsageLegacyBranches(t *testing.T) {
	source := legacyV5(t)
	fixtureSQL(t, source, `
	UPDATE nodes SET at=unixepoch('2026-11-13T12:01:00Z')*1000,
	  reported_usage='{"model":"ignored","promptTokens":900,"cacheHitTokens":90,"completionTokens":9}';
	UPDATE nodes SET reported_usage='{"model":"other","promptTokens":17,"cacheHitTokens":4,"completionTokens":2}' WHERE id='a';
	UPDATE nodes SET reported_usage='{"model":"main","promptTokens":10,"cacheHitTokens":2,"completionTokens":1}',
	  original='{"send_date":"2020-01-01T00:00:00Z"}' WHERE id='b';
	UPDATE nodes SET role='character',hidden=1,reported_usage='{"model":"main","promptTokens":20,"cacheHitTokens":4,"completionTokens":3}' WHERE id='b1';
	INSERT INTO nodes(id,chat_id,parent_id,depth,role,speaker,text,at,reported_usage) VALUES
	 ('anon','story','b1',4,'character','X','anonymous',0,'{"promptTokens":5,"cacheHitTokens":1,"completionTokens":2}'),
	 ('zero','story','anon',5,'character','X','zero',0,'{"model":null,"promptTokens":0,"cacheHitTokens":0,"completionTokens":0}'),
	 ('estimated','story','zero',6,'character','X','estimate',0,NULL),
	 ('continued','story','estimated',7,'character','X','continued',0,json_object('model','main','promptTokens',7,'cacheHitTokens',1,'completionTokens',4,'startedAtMs',unixepoch('2026-11-16T09:00:00Z')*1000)),
	 ('pending','story','continued',8,'character','X','old',0,'{"model":"pending","promptTokens":11,"cacheHitTokens":2,"completionTokens":1}'),
	 ('sys','story','pending',9,'system','X','system',0,'{"model":"sys","promptTokens":11,"cacheHitTokens":2,"completionTokens":1}'),
	 ('note','story','sys',10,'narrator','X','narration',0,'{"model":"note","promptTokens":11,"cacheHitTokens":2,"completionTokens":1}');
	UPDATE nodes SET usage='{"model":"estimate","promptTokens":99,"cacheHitTokens":1,"completionTokens":1}' WHERE id='estimated';
	UPDATE nodes SET stream_text='new' WHERE id='pending';
	UPDATE nodes SET selected_child_id=(SELECT child.id FROM nodes child WHERE child.parent_id=nodes.id) WHERE depth>=3;
	UPDATE chats SET current_leaf_id='note';`)
	l := migrateUsage(t, source)
	card, id := legacyID("card", "card"), legacyID("chat", "story")
	check := func(want []PathUsage) {
		t.Helper()
		got, err := l.PathUsage(card, id)
		if err != nil || !slices.Equal(got, want) {
			t.Fatal(got, err)
		}
	}
	main := []PathUsage{{"", 4, 0, 5, 1, 2, 2}, {"main", 1, 9, 7, 1, 4, 1}, {"main", 5, 12, 30, 6, 4, 2}}
	check(main)
	chat, err := l.Open(card, id)
	if err != nil {
		t.Fatal(err)
	}
	other := chat.Branches[1].Choices[0].Node
	if _, err = l.Change(card, id, other, "select", ""); err != nil {
		t.Fatal(err)
	}
	alternate := []PathUsage{{"other", 5, 12, 17, 4, 2, 1}}
	check(alternate)
	removed, err := l.DeleteFrom(card, id, other)
	if err != nil {
		t.Fatal(err)
	}
	check(main)
	if _, err = l.UndoDeleteFrom(card, id, removed.Token); err != nil {
		t.Fatal(err)
	}
	check(alternate)
}

func TestPathUsageSchemaFour(t *testing.T) {
	source := legacyFixture(t)
	schema, err := os.ReadFile(fixtureDir + "t24_schema_v4.sql")
	if err != nil {
		t.Fatal(err)
	}
	fixtureSQL(t, source, string(schema)+`
	INSERT INTO chats(id,character_id,title,created_at,updated_at) VALUES('c','card','old',1,2);
	INSERT INTO nodes(id,chat_id,parent_id,depth,role,speaker,text,at,extra) VALUES
	 ('v','c',NULL,1,'character','X','valid',0,'{"dshgo":{"inspection":{"version":1.0,"chatId":"c","nodeId":"v","reportedUsage":{"model":"M","promptTokens":12,"cacheHitTokens":3,"completionTokens":4}}}}'),
	 ('z','c','v',2,'character','X','zero',0,'{"dshgo":{"inspection":{"version":1,"chatId":"c","nodeId":"z","reportedUsage":{"promptTokens":0,"cacheHitTokens":0,"completionTokens":0}}}}'),
	 ('a','c','z',3,'character','X','wrong chat',0,'{"dshgo":{"inspection":{"version":1,"chatId":"another","nodeId":"a","reportedUsage":{"promptTokens":1,"cacheHitTokens":2,"completionTokens":3}}}}'),
	 ('b','c','a',4,'character','X','wrong node',0,'{"dshgo":{"inspection":{"version":1,"chatId":"c","nodeId":"wrong","reportedUsage":{"promptTokens":4,"cacheHitTokens":2,"completionTokens":3}}}}'),
	 ('d','c','b',5,'character','X','bad count',0,'{"dshgo":{"inspection":{"version":1,"chatId":"c","nodeId":"d","reportedUsage":{"promptTokens":"12","cacheHitTokens":3,"completionTokens":4}}}}'),
	 ('e','c','d',6,'character','X','missing count',0,'{"dshgo":{"inspection":{"version":1,"chatId":"c","nodeId":"e","reportedUsage":{"cacheHitTokens":3,"completionTokens":4}}}}'),
	 ('f','c','e',7,'character','X','recovered',0,'{"dshgo":{"inspection":{"version":1,"chatId":"c","nodeId":"f","reportedUsage":{"promptTokens":22,"cacheHitTokens":3,"completionTokens":4}}}}');
	UPDATE nodes SET stream_text='' WHERE id='f';
	UPDATE nodes SET selected_child_id=(SELECT child.id FROM nodes child WHERE child.parent_id=nodes.id);
	UPDATE chats SET selected_root_id='v',current_leaf_id='f';`)
	l := migrateUsage(t, source)
	got, err := l.PathUsage(legacyID("card", "card"), legacyID("chat", "c"))
	want := []PathUsage{{"", 4, 0, 0, 0, 0, 1}, {"M", 4, 0, 12, 3, 4, 1}}
	if err != nil || !slices.Equal(got, want) {
		t.Fatal(got, err)
	}
}

func TestPathUsageMigratedGroup(t *testing.T) {
	source := legacyGroupFixture(t)
	fixtureSQL(t, source, `
	UPDATE nodes SET reported_usage='{"model":"helper","promptTokens":66,"cacheHitTokens":3,"completionTokens":1,"startedAtMs":0}',
	  at=unixepoch('2026-11-15T01:30:00+02:00')*1000,hidden=1 WHERE id='right';
	UPDATE nodes SET reported_usage='{"model":"helper","promptTokens":3,"cacheHitTokens":2,"completionTokens":1}',
	  at=unixepoch('2026-11-15T01:30:00+02:00')*1000 WHERE id='host';`)
	l := migrateUsage(t, source)
	card := legacyID("card", "card")
	got, err := l.PathUsage(card, legacyID("chat", "group"))
	want := []PathUsage{{"helper", 4, 0, 66, 3, 1, 1}, {"helper", 6, 23, 3, 2, 1, 1}}
	if err != nil || !slices.Equal(got, want) {
		t.Fatal(got, err)
	}
	if empty, err := l.PathUsage(card, legacyID("chat", "empty")); err != nil || empty == nil || len(empty) != 0 {
		t.Fatal(empty, err)
	}
}

func TestPathUsagePendingContinuation(t *testing.T) {
	l, card, chat := searchChat(t, `{"user_name":"Guest"}
{"mes":"Original"}`)
	if got, err := l.PathUsage(card, chat.ID); err != nil || got == nil || len(got) != 0 {
		t.Fatal(got, err)
	}
	path, err := l.path(card, chat.ID)
	if err != nil {
		t.Fatal(err)
	}
	tree, err := readTree(path)
	if err != nil {
		t.Fatal(err)
	}
	tree[1].Usage = &ReportedUsage{Model: "previous", PromptTokens: 31}
	if err = save(path+".tree", encoded(tree)); err != nil {
		t.Fatal(err)
	}
	for _, abort := range []bool{false, true} {
		ctx, cancel := context.WithCancel(t.Context())
		server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if got, err := l.PathUsage(card, chat.ID); err != nil || len(got) != 0 {
				t.Error(got, err)
			}
			if abort {
				cancel()
			}
			w.WriteHeader(503)
		}))
		_, err = l.ContinueReply(ctx, card, chat.ID, 1, Channel{Endpoint: server.URL, Model: "next"}, Channel{}, nil)
		cancel()
		server.Close()
		if err == nil || abort && !errors.Is(err, context.Canceled) {
			t.Fatal(err)
		}
		if got, err := l.PathUsage(card, chat.ID); err != nil || !slices.Equal(got, []PathUsage{{"previous", 4, 0, 31, 0, 0, 1}}) {
			t.Fatal(got, err)
		}
	}
	tree[1].Next = 1
	if err = save(path+".tree", encoded(tree)); err != nil {
		t.Fatal(err)
	}
	if _, err = l.PathUsage(card, chat.ID); !errors.Is(err, errNode) {
		t.Fatal(err)
	}
	if _, err = l.PathUsage(card, "UNKNOWN"); !errors.Is(err, errChatMissing) {
		t.Fatal(err)
	}
}
