package names

import (
	"fmt"
	"math/rand"
	"time"
)

var (
	adjectives = []string{
		"Happy", "Clever", "Brave", "Swift", "Bright",
		"Calm", "Bold", "Wise", "Kind", "Cool",
		"Quick", "Smart", "Gentle", "Strong", "Cheerful",
		"Eager", "Friendly", "Jolly", "Lively", "Merry",
		"Noble", "Proud", "Quiet", "Silly", "Witty",
	}

	animals = []string{
		"Panda", "Tiger", "Eagle", "Dolphin", "Fox",
		"Wolf", "Bear", "Hawk", "Owl", "Lion",
		"Penguin", "Koala", "Otter", "Falcon", "Lynx",
		"Raven", "Shark", "Whale", "Leopard", "Cheetah",
		"Raccoon", "Badger", "Moose", "Bison", "Cobra",
	}
)

var rng *rand.Rand

func init() {
	rng = rand.New(rand.NewSource(time.Now().UnixNano()))
}

// GenerateRandomName generates a random name in the format "Adjective Animal"
func GenerateRandomName() string {
	adjective := adjectives[rng.Intn(len(adjectives))]
	animal := animals[rng.Intn(len(animals))]
	return fmt.Sprintf("%s %s", adjective, animal)
}

