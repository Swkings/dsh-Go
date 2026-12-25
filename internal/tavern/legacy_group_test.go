package tavern

import (
	"errors"
	"os"
	"path/filepath"
	"slices"
	"testing"
)

func legacyGroupFixture(t *testing.T) string {
	t.Helper()
	source := legacyFixture(t)
	raw, err := os.ReadFile(fixtureDir + "spreset/schema17.sqlite3")
	if err != nil {
		t.Fatal(err)
	}
	fixtureFile(t, filepath.Join(source, legacyDB), raw)
	if err = os.CopyFS(filepath.Join(source, "characters", "actor"), os.DirFS(filepath.Join(source, "characters", "card"))); err != nil {
		t.Fatal(err)
	}
	fixtureSQL(t, source, `
		INSERT INTO chats(id,character_id,title,created_at,updated_at)
		VALUES ('group','card','同名角色',1,2), ('empty','card','空群',1,2);
		INSERT INTO group_chats(chat_id,activation,max_speakers,allow_self_responses,initial_state)
		VALUES ('group','listOrder',3,1,'{}'),
		       ('empty','manual',1,0,'{"variables":{"count":7},"stChatId":"empty","greetingIndex":1}');
		INSERT INTO group_members(chat_id,character_id,position,talkativeness,muted,model_role)
		VALUES ('group','actor',8,0.7,1,'main'), ('group','missing',2,0.25,0,'helper');
		INSERT INTO nodes(id,chat_id,parent_id,depth,role,speaker,text,at,speaker_character_id)
		VALUES ('host','group',NULL,1,'character','风铃','起点',1,'card'),
		       ('user','group','host',2,'user','玩家','请说',2,NULL),
		       ('left','group','user',3,'character','风铃','已离群',3,'former'),
		       ('right','group','user',3,'character','风铃','仍在群',4,'actor');
		UPDATE nodes SET selected_child_id='user' WHERE id='host';
		UPDATE nodes SET selected_child_id='right' WHERE id='user';
		UPDATE chats SET selected_root_id='host',current_leaf_id='right' WHERE id='group';`)
	return source
}

func TestLegacyGroup(t *testing.T) {
	source := legacyGroupFixture(t)
	lib := Library{dir: t.TempDir()}
	p, err := lib.Preview(t.Context(), zipFixtureVersion(t, source, false, 17))
	if err != nil || p.Version != 17 || p.Chats != 3 || p.Messages != 7 || p.Cards != 2 {
		t.Fatal(p, err)
	}
	if err = lib.Confirm(t.Context(), p.ID); err != nil {
		t.Fatal(err)
	}
	host, actor := legacyID("card", "card"), legacyID("card", "actor")
	id := legacyID("chat", "group")
	chat, err := lib.Open(host, id)
	if err != nil || chat.Title != "同名角色" || chat.Group == nil {
		t.Fatal(chat, err)
	}
	g := chat.Group
	want := []GroupMember{
		{CharacterID: legacyID("card", "missing"), Talkativeness: 0.25, ModelRole: "helper"},
		{CharacterID: actor, Talkativeness: 0.7, Muted: true, ModelRole: "main"},
	}
	if g.Title != chat.Title || g.Activation != "listOrder" || !g.AllowSelfResponses || g.MaxSpeakersPerTurn != 3 || !slices.Equal(g.Members, want) {
		t.Fatalf("lost roster or preferences: %+v", g)
	}
	b := chat.Branches
	if len(b) != 3 || b[0].SpeakerID != host || b[1].SpeakerID != "" || b[2].SpeakerID != actor || len(b[2].Choices) != 2 {
		t.Fatalf("lost speaker identity: %+v", b)
	}
	chat, err = lib.Change(host, id, b[2].Choices[0].Node, "select", "")
	if err != nil || chat.Group == nil || chat.Branches[2].SpeakerID != legacyID("card", "former") {
		t.Fatal(chat, err)
	}
	empty, err := lib.Open(host, legacyID("chat", "empty"))
	if err != nil || empty.Group == nil || empty.Group.Members == nil || len(empty.Group.Members) != 0 || len(empty.Messages) != 0 {
		t.Fatal(empty, err)
	}
	seed, err := readTree(filepath.Join(lib.dir, host, empty.ID))
	if err != nil {
		t.Fatal(err)
	}
	var macros macroContext
	macros.bindState(seed, 0, empty.ID)
	if macros.local["count"] != float64(7) || macros.chatID != "empty" || seed[0].World == nil ||
		seed[0].World.Greeting == nil || *seed[0].World.Greeting != 1 {
		t.Fatal("lost initial state for group without greetings")
	}
	single, err := lib.Open(host, legacyID("chat", "legacy-chat"))
	if err != nil || single.Group != nil || single.Branches[0].SpeakerID != host {
		t.Fatal(single, err)
	}
}

func TestLegacyGroupInvalidSchemaOrEnum(t *testing.T) {
	for _, statement := range []string{
		"UPDATE group_chats SET activation='unsupported'",
		"UPDATE group_members SET model_role='unknown'",
		"PRAGMA ignore_check_constraints=ON; UPDATE group_chats SET max_speakers=0",
		"DROP TABLE group_members",
		"UPDATE chats SET character_id='missing-host' WHERE id='group'",
	} {
		source := legacyGroupFixture(t)
		fixtureSQL(t, source, statement)
		lib := Library{dir: t.TempDir()}
		if _, err := lib.Preview(t.Context(), source); !errors.Is(err, errDatabase) {
			t.Errorf("%s: %v", statement, err)
		}
	}
}
