package main

import (
	"crypto/rand"
	"database/sql"
	"errors"
	"fmt"
	"math/big"
	"regexp"
	"strings"
)

// Each word is short, concrete, and suitable beside every word in the other list.
var nameVerbs = strings.Fields(`Amble Arrange Balance Beam Bend Blink Bloom Bob Bounce Brush Build Bundle Carry Cheer Chime Chirp Circle Climb Coast Color Count Cruise Dance Bake Dash Doodle Drift Drip Greet Dust Echo Float Flow Flutter Fold Gather Glide Glow Grow Guide Gust Hike Hop Hover Hum Jingle Join Jot Jump Juggle Keep Knit Land Laugh Lift Light Loop March Gaze Mend Nod Move Nest Nudge Paddle Paint Patch Pause Peek Pick Chat Play Plod Pluck Point Polish Pour Prance Print Hatch Quilt Race Rain Rake Reach Read Rest Ride Ripple Rise Roam Roll Sail Scoop Scrub Seek Grin Shape Share Shine Ship Shiver Shop Show Shuffle Sing Sketch Skip Slide Smile Spin Splash Sprout Stack Stand Step Stir Stroll Sway Sweep Swim Swing Tangle Tap Tend Thaw Tick Sprint Tidy Tilt Tinker Trace Trail Trek Trim Twirl Wade Walk Waltz Wander Warm Wave Weave Whirl Whisk Wiggle Wink Wrap Zip Zoom`)
var nameNouns = strings.Fields(`Acorn Amber Apple Aspen Atlas Azure Badger Bagel Bamboo Banner Basil Basket Bay Bean Bell Berry Birch Bird Bloom Boat Bobbin Book Breeze Brook Bubble Bunny Button Cactus Candle Canoe Canvas Cedar Chip Cloud Clover Cocoa Comet Coral Creek Daisy Dapple Dawn Dew Dove Dune Echo Elm Ember Finch Fern Fiddle Field Fir Flake Flora Flower Foal Forest Fox Frond Garden Gem Ginger Glade Glow Grove Gull Hazel Heron Hill Honey Hoop Hornet Iris Isle Ivy Jade Juniper Kite Kiwi Lake Lamb Lamp Lark Leaf Lemon Lilac Lily Linen Loon Maple Marble Meadow Melon Mint Mist Moon Moss Moth Mouse Muffin Nectar Nest Newt Nook Oak Ocean Olive Opal Orbit Orchid Otter Owl Panda Paper Peach Pearl Pebble Petal Pine Pipit Plum Poppy Pond Pony Puffin Quilt Quill Rain Reed Reef Ribbon Ridge River Robin Rose Rowan Sail Sand Satin Seed Shell Shore Sky Slate Snail Snow Song Sparrow Spruce Star Stone Sun Swan Teacup Thistle Tide Tiger Tulip Twig Valley Vapor Velvet Violet Wave Willow Wind Wing Wren Yarn Yew Zebra Zephyr`)

var usernamePattern = regexp.MustCompile(`^[A-Za-z][A-Za-z0-9_-]{2,23}$`)
var reservedNames = map[string]bool{
	"admin": true, "administrator": true, "modelpuddle": true, "puddle": true, "root": true, "system": true, "support": true, "staff": true, "moderator": true, "demo": true, "anonymous": true, "null": true, "undefined": true, "you": true, "me": true, "settings": true, "login": true, "logout": true,
}

func validUsername(name string) error {
	if !usernamePattern.MatchString(name) {
		return errors.New("name must be 3 to 24 characters, start with a letter, and use only letters, digits, _ or -")
	}
	if reservedNames[strings.ToLower(name)] {
		return errors.New("that name is reserved")
	}
	return nil
}

func cryptoPick(max int) (int, error) {
	n, err := rand.Int(rand.Reader, big.NewInt(int64(max)))
	if err != nil {
		return 0, err
	}
	return int(n.Int64()), nil
}

func generateUniqueName(db *sql.DB, pick func(int) (int, error), reserved map[string]bool) (string, error) {
	if reserved == nil {
		reserved = map[string]bool{}
	}
	for attempt := 0; attempt < 100; attempt++ {
		vi, err := pick(len(nameVerbs))
		if err != nil {
			return "", err
		}
		ni, err := pick(len(nameNouns))
		if err != nil {
			return "", err
		}
		number, err := pick(9900)
		if err != nil {
			return "", err
		}
		if vi < 0 || vi >= len(nameVerbs) || ni < 0 || ni >= len(nameNouns) || number < 0 || number >= 9900 {
			return "", errors.New("invalid name picker result")
		}
		name := fmt.Sprintf("%s%s%d", nameVerbs[vi], nameNouns[ni], 100+number)
		key := strings.ToLower(name)
		if reserved[key] {
			continue
		}
		var exists int
		if err = db.QueryRow("SELECT count(*) FROM users WHERE name=? COLLATE NOCASE", name).Scan(&exists); err != nil {
			return "", err
		}
		if exists == 0 {
			return name, nil
		}
	}
	return "", errors.New("could not allocate a unique name")
}

func registerAccount(db *sql.DB, id, sub, email string) (string, error) {
	var existing string
	err := db.QueryRow("SELECT id FROM users WHERE google_sub=?", sub).Scan(&existing)
	if err == nil {
		_, err = db.Exec("UPDATE users SET email=? WHERE id=?", email, existing)
		return existing, err
	}
	if err != sql.ErrNoRows {
		return "", err
	}
	for attempt := 0; attempt < 20; attempt++ {
		name, err := generateUniqueName(db, cryptoPick, nil)
		if err != nil {
			return "", err
		}
		color, err := newAvatarColor()
		if err != nil {
			return "", err
		}
		_, err = db.Exec("INSERT INTO users(id,google_sub,email,name,created_at,avatar_color) VALUES(?,?,?,?,?,?) ON CONFLICT(google_sub) DO UPDATE SET email=excluded.email", id, sub, email, name, now(), color)
		if err == nil {
			return id, nil
		}
		var count int
		if scanErr := db.QueryRow("SELECT count(*) FROM users WHERE name=? COLLATE NOCASE", name).Scan(&count); scanErr != nil || count == 0 {
			return "", err
		}
	}
	return "", errors.New("could not allocate a unique name")
}
