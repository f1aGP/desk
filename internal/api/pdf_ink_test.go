package api

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"sync/atomic"
	"testing"

	"desk/internal/agent"
	"desk/internal/reading"
)

func TestPDFInkAndResume(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("test extraction stub uses /bin/sh")
	}
	db, dir := newTestDB(t), t.TempDir()
	book, err := reading.NewStore(db).SavePDF(t.Context(), dir, "os", "book.pdf", strings.NewReader("%PDF-1.7\n"))
	if err != nil {
		t.Fatal(err)
	}
	// Keep this test independent of Python/PyMuPDF and external providers.
	worker := filepath.Join(dir, "extract")
	const script = `#!/bin/sh
case "$4" in
  2) echo '[{"id":1,"text":"进入就绪态","boxes":[[0,0,0.1,0.1],[0.1,0,0.2,0.1],[0.2,0,0.3,0.1],[0.3,0,0.4,0.1],[0.4,0,0.5,0.1]]}]';;
  3) echo '[]';;
  *) echo 'null';;
esac
`
	if err := os.WriteFile(worker, []byte(script), 0700); err != nil {
		t.Fatal(err)
	}
	t.Setenv("DESK_PDF_PYTHON", worker)
	var calls atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls.Add(1)
		var payload struct {
			Messages []struct{ Content string }
			Tools    json.RawMessage
		}
		if err := json.NewDecoder(r.Body).Decode(&payload); err != nil || len(payload.Messages) != 2 || payload.Tools != nil {
			t.Errorf("unexpected completion: %+v, %v", payload, err)
			return
		}
		input := payload.Messages[1].Content
		if strings.Contains(payload.Messages[0].Content, "阅读提纲") {
			if input != `[{"id":1,"text":"就绪态"}]` {
				t.Errorf("unexpected breakdown scope: %s", input)
			}
			fmt.Fprint(w, `{"choices":[{"message":{"role":"assistant","content":"{\"groups\":[{\"title\":\"进程状态\",\"points\":[{\"start\":1,\"end\":1,\"point\":\"就绪\",\"detail\":\"处于就绪态\"}]}]}"}}]}`)
			return
		}
		if strings.Contains(input, "仅批选段") {
			if !strings.Contains(input, `"text":"就绪态"`) || strings.Contains(input, "进入") || strings.Contains(input, "boxes") {
				t.Errorf("wrong selection scope: %s", input)
			}
		} else if !strings.Contains(input, "进入就绪态") || !strings.Contains(input, "圈出重点") || strings.Contains(input, "boxes") {
			t.Errorf("unexpected evidence: %s", input)
		}
		fmt.Fprint(w, `{"choices":[{"message":{"role":"assistant","content":"{\"marks\":[{\"line_id\":1,\"quote\":\"就绪态\",\"kind\":\"circle\",\"color\":\"red\",\"note\":\"还要等调度\"}]}"}}]}`)
	}))
	defer server.Close()
	provider, err := agent.NewProvider(server.URL+"/v1", "", "fake")
	if err != nil {
		t.Fatal(err)
	}
	router := NewRouter(db, nil, dir)
	base := fmt.Sprintf("/api/subjects/os/materials/%d", book.ID)
	request := func(method, path, body string, want int) string {
		t.Helper()
		req := httptest.NewRequest(method, path, strings.NewReader(body))
		req.Header.Set("Content-Type", "application/json")
		res := httptest.NewRecorder()
		router.ServeHTTP(res, req)
		if res.Code != want {
			t.Fatalf("%s %s: got %d, want %d: %s", method, path, res.Code, want, res.Body)
		}
		return res.Body.String()
	}
	const command = `{"instruction":"圈出重点"}`
	path := base + "/pages/2/ink"
	request("POST", path, command, 503)
	if sample := request("POST", path, `{"preview":true}`, 200); !strings.Contains(sample, `"id":0`) {
		t.Fatal(sample)
	}
	router = NewRouter(db, provider, dir)
	request("POST", strings.Replace(path, "/os/", "/network/", 1), command, 404)
	request("POST", path, `{"instruction":"伪造","lines":[]}`, 400)
	request("POST", path, `{"instruction":"圈出重点","selection":"不存在"}`, 422)
	request("POST", path, `{"instruction":"圈出重点","selection":""}`, 422)
	if sample := request("POST", path, `{"preview":true,"selection":"进入"}`, 200); !strings.Contains(sample, `"quote":"进入"`) || !strings.Contains(sample, `"line_end":0.5`) {
		t.Fatal(sample)
	}
	request("POST", base+"/pages/3/ink", command, 422)
	request("POST", base+"/pages/7/ink", command, 404)
	if got := request("GET", base+"/ink", "", 200); got != `{"batches":[]}` || calls.Load() != 0 {
		t.Fatal("preview or invalid request persisted ink or called the provider", got)
	}
	got := request("POST", path, command, 200)
	var batch reading.InkBatch
	if json.Unmarshal([]byte(got), &batch) != nil || batch.ID <= 0 || batch.Page != 2 || len(batch.Marks) != 1 ||
		batch.Marks[0].Rect != [4]float64{.2, 0, .5, .1} || batch.Marks[0].LineEnd != .5 {
		t.Fatalf("ink on wrong text: %s", got)
	}
	got = request("POST", path, `{"instruction":"仅批选段","selection":"就 绪态"}`, 200)
	var selected reading.InkBatch
	if json.Unmarshal([]byte(got), &selected) != nil || len(selected.Marks) != 1 || selected.Marks[0].Rect != batch.Marks[0].Rect {
		t.Fatal(got)
	}
	request("DELETE", fmt.Sprintf("%s/ink/%d", base, selected.ID), "", 204)
	request("POST", path, `{"breakdown":true,"preview":true}`, 422)
	request("POST", path, `{"breakdown":true,"instruction":"不能混入其他指令"}`, 422)
	request("POST", path, `{"breakdown":true,"selection":"不可定位"}`, 422)
	got = request("POST", path, `{"breakdown":true,"selection":"就绪态"}`, 200)
	var points reading.InkBatch
	if json.Unmarshal([]byte(got), &points) != nil || len(points.Marks) != 1 || points.Marks[0].Kind != "point" ||
		len(points.Marks[0].Rects) != 1 || points.Marks[0].Rects[0] != selected.Marks[0].Rect || points.Marks[0].Topic != "进程状态" {
		t.Fatal(got)
	}
	request("PUT", base+"/position", `{"locator":0}`, 400)
	request("PUT", base+"/position", `{"locator":1}`, 204)
	request("PUT", base+"/position", `{"locator":2,"source_anchor":"y:0.35"}`, 204)
	request("PUT", strings.Replace(base, "/os/", "/network/", 1)+"/position", `{"locator":8}`, 404)
	router = NewRouter(db, nil, dir)
	if got := request("GET", base+"/position", "", 200); !strings.Contains(got, `"locator":2,"source_anchor":"y:0.35"`) {
		t.Fatal(got)
	}
	if got := request("GET", base+"/ink", "", 200); !strings.Contains(got, "还要等调度") || !strings.Contains(got, "处于就绪态") {
		t.Fatal(got)
	}
	request("DELETE", fmt.Sprintf("%s/ink/%d", base, points.ID), "", 204)
	request("DELETE", fmt.Sprintf("%s/ink/%d", base, batch.ID), "", 204)
	if got := request("GET", base+"/ink", "", 200); got != `{"batches":[]}` || calls.Load() != 3 {
		t.Fatalf("ink=%s, calls=%d", got, calls.Load())
	}
}
