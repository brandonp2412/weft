package tui

import (
	"bytes"
	_ "embed"
	"fmt"
	"image"
	"time"

	"weft/internal/store"
)

const demoImageID = "$demo-image"

// demoAvatar is a made-up room avatar URI that the demo preloads.
const demoAvatar = "mxc://weft.local/garden"

// CC0 photo: https://commons.wikimedia.org/wiki/File:A_curious_kitten_(Pixabay).jpg
//
//go:embed demo-kitten.jpg
var demoImage []byte

func SeedDemo(db *store.Store) error {
	rooms := []store.Room{{ID: "!studio:weft.local", Name: "The studio", Topic: "Work in progress and general chat", Encrypted: true, Unread: 3}, {ID: "!matrix:weft.local", Name: "Matrix development", Topic: "Matrix client development", Unread: 12}, {ID: "!garden:weft.local", Name: "The garden", Topic: "Gardening chat", Avatar: demoAvatar, Encrypted: true}, {ID: "!alex:weft.local", Name: "Alex", Encrypted: true}}
	now := time.Now().Add(-45 * time.Minute)
	for i, r := range rooms {
		for field, value := range map[string]any{"name": r.Name, "topic": r.Topic, "avatar": r.Avatar, "membership": "join", "encrypted": r.Encrypted, "unread": r.Unread} {
			if e := db.RoomField(r.ID, field, value); e != nil {
				return e
			}
		}
		_ = db.SetMember(r.ID, "@alex:weft.local", "Alex")
		_ = db.SetMember(r.ID, "@you:weft.local", "You")
		_ = db.SetMember(r.ID, "@sam:weft.local", "Sam")
		if i > 0 {
			_ = db.SaveMessage(store.Message{ID: fmt.Sprintf("$demo-room-%d", i), RoomID: r.ID, Sender: "@alex:weft.local", Body: []string{"", "pushed the sync fix, can someone test it?", "finally got the tomatoes planted", "you free on Saturday?"}[i], Kind: "m.text", TS: now.Add(-time.Duration(i) * time.Hour).UnixMilli(), Encrypted: r.Encrypted}, false)
		}
	}
	texts := []struct{ sender, body string }{{"@alex:weft.local", "morning, anyone else tired of having a whole browser open just for chat?"}, {"@sam:weft.local", "yeah, I'd rather have it in my terminal"}, {"@you:weft.local", "that's why I started weft"}, {"@alex:weft.local", "does it work with encrypted rooms?"}, {"@you:weft.local", "Yep, mautrix-go handles messages and files. You can verify from another client or use /recover to restore your keys."}, {"@sam:weft.local", "oh nice, replies and reactions work too. just edited my typo"}, {"@alex:weft.local", "Ctrl+K switches rooms btw. Ctrl+↑ selects a message and PgUp scrolls back."}, {"@you:weft.local", "much better, I can leave this next to my editor"}, {"@sam:weft.local", "F1 has the shortcuts too. anyway look at this little guy"}}
	for i, t := range texts {
		e := db.SaveMessage(store.Message{ID: fmt.Sprintf("$demo-%d", i+1), RoomID: rooms[0].ID, Sender: t.sender, Body: t.body, Kind: "m.text", TS: now.Add(time.Duration(i) * 5 * time.Minute).UnixMilli(), Encrypted: true}, false)
		if e != nil {
			return e
		}
	}
	_ = db.Relation("$reaction1", rooms[0].ID, "$demo-3", "@alex:weft.local", "reaction", "🧶", now.UnixMilli())
	_ = db.Relation("$reaction2", rooms[0].ID, "$demo-3", "@sam:weft.local", "reaction", "🧶", now.UnixMilli())
	dimensions, _, err := image.DecodeConfig(bytes.NewReader(demoImage))
	if err != nil {
		return err
	}
	return db.SaveMessage(store.Message{
		ID: demoImageID, RoomID: rooms[0].ID, Sender: "@sam:weft.local",
		Body: "kitten.jpg", Kind: "m.image", TS: now.Add(45 * time.Minute).UnixMilli(),
		Encrypted: true,
		Raw:       []byte(fmt.Sprintf(`{"content":{"info":{"w":%d,"h":%d}}}`, dimensions.Width, dimensions.Height)),
	}, false)
}
