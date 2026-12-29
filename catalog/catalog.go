package catalog

import (
	_ "embed"
	"encoding/json"
)

//go:embed courses.json
var source []byte

type Course struct {
	Title    string   `json:"title"`
	Chapters []string `json:"chapters"`
}

func Courses() map[string]Course {
	var courses map[string]Course
	if err := json.Unmarshal(source, &courses); err != nil {
		panic(err)
	}
	return courses
}
