package web_test

import (
	"bufio"
	"context"
	"net/http"
	"net/url"
	"strings"
	"testing"
	"time"

	"github.com/matryer/is"
)

// newTodoApp signs in the development user, who gets user id 1, with a
// household and a to-do list.
func newTodoApp(t *testing.T) *testApp {
	t.Helper()
	app := newDevApp(t)
	app.devLogin()
	app.createHousehold("Hemmet")
	if resp := app.post("/households/1/todos", url.Values{"name": {"Hemmet"}}); resp.header.Get("Location") != "/todos/1" {
		t.Fatalf("create to-do list: status %d, location %q", resp.status, resp.header.Get("Location"))
	}
	return app
}

func today() string    { return time.Now().In(time.Local).Format("2006-01-02") }
func tomorrow() string { return time.Now().In(time.Local).AddDate(0, 0, 1).Format("2006-01-02") }

func TestTodoFlow(t *testing.T) {
	is := is.New(t)
	app := newTodoApp(t)

	is.True(strings.Contains(app.get("/").body, `href="/todos/1"`))

	resp := app.htmx(http.MethodPost, "/todos/1/tasks", url.Values{"title": {"Ring rörmokaren"}})
	is.Equal(resp.status, http.StatusOK)
	is.True(strings.Contains(resp.body, `<span class="name">Ring rörmokaren</span>`))
	is.True(strings.Contains(resp.body, ">Att göra<")) // only undated tasks: no need to say so
	is.True(strings.Contains(resp.body, `hx-post="/todos/1/tasks/1/done/0"`))

	// The edit page sets a note, dates, a time and the assignee.
	page := app.get("/todos/1/tasks/1").body
	is.True(strings.Contains(page, `value="Ring rörmokaren"`))
	is.True(strings.Contains(page, `<option value="1">dev</option>`))
	resp = app.post("/todos/1/tasks/1", url.Values{
		"title":         {"Ring rörmokaren"},
		"note":          {"Droppar i köket"},
		"planned_date":  {today()},
		"planned_time":  {"23:59"},
		"deadline_date": {tomorrow()},
		"assignee":      {"1"},
	})
	is.Equal(resp.status, http.StatusSeeOther)
	is.Equal(resp.header.Get("Location"), "/todos/1")
	page = app.get("/todos/1").body
	is.True(strings.Contains(page, "Idag 23:59"))
	is.True(strings.Contains(page, "Senast Imorgon"))
	is.True(strings.Contains(page, `class="avatar c1" title="dev"`))
	is.True(strings.Contains(app.get("/").body, "Att göra idag")) // the start page lists it

	// Invalid input is refused.
	is.Equal(app.post("/todos/1/tasks/1", url.Values{"title": {""}}).status, http.StatusBadRequest)
	is.Equal(app.post("/todos/1/tasks/1", url.Values{"title": {"x"}, "planned_time": {"10:00"}}).status, http.StatusBadRequest)
	is.Equal(app.post("/todos/1/tasks/1", url.Values{"title": {"x"}, "repeat": {"week"}}).status, http.StatusBadRequest) // no date
	is.Equal(app.post("/todos/1/tasks/1", url.Values{"title": {"x"}, "assignee": {"99"}}).status, http.StatusBadRequest)

	// Completing shows an undo toast; the task moves to "Klart".
	resp = app.htmx(http.MethodPost, "/todos/1/tasks/1/done/0", nil)
	is.Equal(resp.status, http.StatusOK)
	is.True(strings.Contains(resp.body, `class="item task checked"`))
	is.True(strings.Contains(resp.body, "Klart"))
	is.True(strings.Contains(resp.body, `hx-post="/todos/1/tasks/1/undone/0"`))
	is.True(strings.Contains(resp.body, "klar"))
	is.True(!strings.Contains(app.get("/").body, "Att göra idag"))

	resp = app.htmx(http.MethodPost, "/todos/1/tasks/1/undone/0", nil)
	is.True(!strings.Contains(resp.body, `checked"`))
	is.True(strings.Contains(resp.body, `hx-post="/todos/1/tasks/1/done/0"`))

	// The log shows who did it.
	app.htmx(http.MethodPost, "/todos/1/tasks/1/done/0", nil)
	is.True(strings.Contains(app.get("/todos/1/tasks/1").body, "Gjort"))

	// Deleting can be undone by creating the task again from its fields.
	resp = app.htmx(http.MethodPost, "/todos/1/tasks/1/delete", nil)
	is.Equal(resp.status, http.StatusOK)
	is.True(strings.Contains(resp.body, "borttagen"))
	is.True(strings.Contains(resp.body, `name="note" value="Droppar i köket"`))
	is.True(strings.Contains(resp.body, `name="planned_time" value="23:59"`))
	resp = app.htmx(http.MethodPost, "/todos/1/tasks", url.Values{
		"title": {"Ring rörmokaren"}, "note": {"Droppar i köket"}, "planned_date": {today()}, "planned_time": {"23:59"},
	})
	is.True(strings.Contains(resp.body, "Ring rörmokaren"))
}

func TestRepeatingTaskMovesOn(t *testing.T) {
	is := is.New(t)
	app := newTodoApp(t)
	app.htmx(http.MethodPost, "/todos/1/tasks", url.Values{"title": {"Ta ut soporna"}})
	resp := app.post("/todos/1/tasks/1", url.Values{
		"title":        {"Ta ut soporna"},
		"planned_date": {today()},
		"repeat":       {"day"},
		"every":        {"2"},
		"from":         {"schedule"},
		"weekday":      {"1"}, // ignored: not a weekly rule
	})
	is.Equal(resp.status, http.StatusSeeOther)
	page := app.get("/todos/1/tasks/1").body
	is.True(strings.Contains(page, `<option value="day" selected>`))
	is.True(strings.Contains(page, `name="only_this"`))

	resp = app.htmx(http.MethodPost, "/todos/1/tasks/1/done/0", nil)
	is.Equal(resp.status, http.StatusOK)
	is.True(strings.Contains(resp.body, "nästa"))                               // the toast tells when
	is.True(strings.Contains(resp.body, `hx-post="/todos/1/tasks/1/done/1"`))   // the next occurrence is open
	is.True(strings.Contains(resp.body, `hx-post="/todos/1/tasks/1/undone/0"`)) // undo in the toast
	is.True(strings.Contains(resp.body, "Varannan dag"))                        // the rule, for screen readers
	is.True(!strings.Contains(resp.body, `class="item task checked"`))

	// Replaying the completion, e.g. from an offline queue, changes nothing.
	resp = app.htmx(http.MethodPost, "/todos/1/tasks/1/done/0", nil)
	is.True(strings.Contains(resp.body, `hx-post="/todos/1/tasks/1/done/1"`))
	is.True(!strings.Contains(resp.body, "nästa"))
}

func TestManualOrderAndFilter(t *testing.T) {
	is := is.New(t)
	app := newTodoApp(t)
	for _, title := range []string{"Alfa", "Beta", "Gamma"} {
		app.htmx(http.MethodPost, "/todos/1/tasks", url.Values{"title": {title}})
	}
	resp := app.post("/todos/1/sort", url.Values{"sort": {"manual"}, "mine": {"1"}})
	is.Equal(resp.header.Get("Location"), "/todos/1?mine=1")
	page := app.get("/todos/1").body
	is.True(strings.Contains(page, `data-reorder="/todos/1/tasks/1/reorder"`))
	is.True(strings.Contains(page, "Flytta ner"))

	resp = app.htmx(http.MethodPost, "/todos/1/tasks/3/reorder", url.Values{"after": {"0"}})
	is.Equal(resp.status, http.StatusOK)
	gamma, alfa := strings.Index(resp.body, ">Gamma<"), strings.Index(resp.body, ">Alfa<")
	is.True(gamma >= 0 && gamma < alfa)
	is.Equal(app.htmx(http.MethodPost, "/todos/1/tasks/3/reorder", url.Values{"after": {"x"}}).status, http.StatusBadRequest)

	// The sort order is the user's own.
	other := app.as("other@example.com")
	app.post("/households/1/invitations", url.Values{"user": {"2"}})
	other.post("/invitations/1/accept", nil)
	is.True(!strings.Contains(other.get("/todos/1").body, "data-reorder"))

	// "Mina" shows only the user's own tasks, also after a change.
	app.post("/todos/1/tasks/1", url.Values{"title": {"Alfa"}, "assignee": {"1"}})
	page = app.get("/todos/1?mine=1").body
	is.True(strings.Contains(page, ">Alfa<"))
	is.True(!strings.Contains(page, ">Beta<"))
	resp = app.do(http.MethodPost, "/todos/1/tasks/2/reorder", url.Values{"after": {"0"}},
		map[string]string{"HX-Request": "true", "HX-Current-URL": app.server.URL + "/todos/1?mine=1"})
	is.True(!strings.Contains(resp.body, ">Beta<"))
	is.True(strings.Contains(resp.body, `hx-get="/todos/1/tasks?mine=1"`))
}

func TestTodoSettings(t *testing.T) {
	is := is.New(t)
	app := newTodoApp(t)
	resp := app.post("/todos/1/rename", url.Values{"name": {"Bilen"}})
	is.Equal(resp.header.Get("Location"), "/todos/1/settings")
	is.True(strings.Contains(app.get("/").body, "Bilen"))
	is.Equal(app.post("/todos/1/rename", url.Values{"name": {" "}}).status, http.StatusBadRequest)

	resp = app.post("/todos/1/delete", nil)
	is.Equal(resp.header.Get("Location"), "/")
	is.Equal(app.get("/todos/1").status, http.StatusNotFound)
}

func TestStartPageCompletesMyTasks(t *testing.T) {
	is := is.New(t)
	app := newTodoApp(t)
	app.htmx(http.MethodPost, "/todos/1/tasks", url.Values{"title": {"Vattna blommorna"}})
	app.post("/todos/1/tasks/1", url.Values{"title": {"Vattna blommorna"}, "planned_date": {today()}, "assignee": {"1"}})

	home := app.get("/").body
	is.True(strings.Contains(home, `id="my-tasks"`))
	is.True(strings.Contains(home, "Vattna blommorna"))
	is.True(!strings.Contains(home, "Hemmet · Hemmet")) // one household: no need to name it
	is.True(strings.Contains(home, "1 uppgift · 1 idag"))

	// Completing from the start page refreshes only its section.
	resp := app.do(http.MethodPost, "/todos/1/tasks/1/done/0", nil,
		map[string]string{"HX-Request": "true", "HX-Target": "my-tasks"})
	is.Equal(resp.status, http.StatusOK)
	is.True(strings.HasPrefix(resp.body, `<section id="my-tasks"`))
	is.True(!strings.Contains(resp.body, "Vattna blommorna"))
}

func TestEventsAreSentWhenATodoListChanges(t *testing.T) {
	is := is.New(t)
	app := newDevApp(t)
	anna := app.as("anna@example.com")
	anna.createHousehold("Hemmet")
	anna.post("/households/1/lists", url.Values{"name": {"ICA"}})
	anna.post("/households/1/todos", url.Values{"name": {"Hemmet"}})

	ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, app.server.URL+"/todos/1/events", nil)
	is.NoErr(err)
	resp, err := anna.client.Do(req)
	is.NoErr(err)
	defer resp.Body.Close()
	is.Equal(resp.Header.Get("Content-Type"), "text/event-stream")

	lines := bufio.NewScanner(resp.Body)
	readUntil := func(want string) bool {
		for lines.Scan() {
			if lines.Text() == want {
				return true
			}
		}
		return false
	}
	is.True(readUntil("retry: 3000"))

	anna.htmx(http.MethodPost, "/todos/1/tasks", url.Values{"title": {"Städa"}})
	is.True(readUntil("event: change"))
}

func TestChecklist(t *testing.T) {
	is := is.New(t)
	app := newTodoApp(t)
	for _, title := range []string{"Blöjor", "Nappar"} {
		app.htmx(http.MethodPost, "/todos/1/tasks", url.Values{"title": {title}})
	}
	app.htmx(http.MethodPost, "/todos/1/tasks/1/done/0", nil)

	// An ordinary list has no reset button.
	page := app.get("/todos/1").body
	is.True(!strings.Contains(page, "Avbocka alla"))
	is.True(strings.Contains(app.get("/todos/1/settings").body, "Gör till checklista"))

	resp := app.post("/todos/1/checklist", url.Values{"checklist": {"1"}})
	is.Equal(resp.header.Get("Location"), "/todos/1/settings")
	is.True(strings.Contains(app.get("/todos/1/settings").body, "Gör till vanlig lista"))
	page = app.get("/todos/1").body
	is.True(strings.Contains(page, `hx-post="/todos/1/reset"`))

	resp = app.htmx(http.MethodPost, "/todos/1/reset", nil)
	is.Equal(resp.status, http.StatusOK)
	is.True(strings.Contains(resp.body, "1 uppgift avbockad"))
	is.True(!strings.Contains(resp.body, `class="item task checked"`))
	is.True(strings.Contains(resp.body, `hx-post="/todos/1/tasks/1/done/1"`)) // the next round

	// Turning it off makes the list ordinary again.
	app.post("/todos/1/checklist", nil)
	is.True(!strings.Contains(app.get("/todos/1").body, "Avbocka alla"))
}

func TestShoppingTaskFromAList(t *testing.T) {
	is := is.New(t)
	app := newTodoApp(t)
	app.post("/households/1/lists", url.Values{"name": {"ICA"}})

	page := app.get("/lists/1").body
	is.True(strings.Contains(page, `hx-post="/lists/1/todos/1"`)) // the to-do list to add it to

	resp := app.htmx(http.MethodPost, "/lists/1/todos/1", nil)
	is.Equal(resp.status, http.StatusOK)
	is.True(strings.Contains(resp.body, "<strong>Handla på ICA</strong> tillagd i Hemmet"))
	is.True(strings.Contains(resp.body, `href="/todos/1/tasks/1"`))
	is.True(strings.Contains(app.get("/todos/1").body, "Handla på ICA"))
	is.True(strings.Contains(app.get("/todos/1/tasks/1").body, `href="/lists/1"`)) // back to the list

	// Asking again while it is open does not add another.
	resp = app.htmx(http.MethodPost, "/lists/1/todos/1", nil)
	is.True(strings.Contains(resp.body, "finns redan i Hemmet"))

	// Finishing the trip on the list completes the task.
	app.post("/lists/1/start", nil)
	app.post("/lists/1/stop", nil)
	task, err := app.store.Task(t.Context(), 1, 1, 1)
	is.NoErr(err)
	is.True(task.Done())

	// A to-do list in another household cannot be used, even by its member.
	app.createHousehold("Stugan")
	app.post("/households/2/todos", url.Values{"name": {"Stugan"}})
	is.Equal(app.htmx(http.MethodPost, "/lists/1/todos/2", nil).status, http.StatusNotFound)
}

func TestSwitchHousehold(t *testing.T) {
	is := is.New(t)
	app := newDevApp(t)
	app.devLogin()
	app.createHousehold("Hemmet")
	app.post("/households/1/lists", url.Values{"name": {"ICA"}})
	app.createHousehold("Stugan") // creating a household switches to it
	app.post("/households/2/lists", url.Values{"name": {"Coop"}})

	home := app.get("/").body
	is.True(strings.Contains(home, "<h1>Stugan</h1>"))
	is.True(strings.Contains(home, ">Coop<"))
	is.True(!strings.Contains(home, ">ICA<")) // only the current household
	is.True(strings.Contains(home, `action="/households/1/select"`))

	resp := app.post("/households/1/select", nil)
	is.Equal(resp.header.Get("Location"), "/")
	home = app.get("/").body
	is.True(strings.Contains(home, "<h1>Hemmet</h1>"))
	is.True(strings.Contains(home, ">ICA<"))
	is.True(!strings.Contains(home, ">Coop<"))

	// The households page lists both and creates new ones.
	page := app.get("/households").body
	is.True(strings.Contains(page, "Visas på startsidan"))
	is.True(strings.Contains(page, ">Stugan<"))
	is.True(strings.Contains(page, `action="/households"`))
}

func TestQuickChoicesInTheTaskMenu(t *testing.T) {
	is := is.New(t)
	app := newTodoApp(t)
	app.htmx(http.MethodPost, "/todos/1/tasks", url.Values{"title": {"Ring rörmokaren"}})

	page := app.get("/todos/1").body
	is.True(strings.Contains(page, `action="/todos/1/tasks/1/plan"`))
	is.True(strings.Contains(page, `name="day" value="tomorrow"`))
	is.True(strings.Contains(page, `name="assignee" value="1"`))

	resp := app.htmx(http.MethodPost, "/todos/1/tasks/1/plan", url.Values{"day": {"tomorrow"}})
	is.Equal(resp.status, http.StatusOK)
	is.True(strings.Contains(resp.body, "Imorgon"))
	resp = app.htmx(http.MethodPost, "/todos/1/tasks/1/assign", url.Values{"assignee": {"1"}})
	is.True(strings.Contains(resp.body, `class="avatar c1" title="dev"`))
	is.True(strings.Contains(resp.body, `title="dev" aria-pressed="true"`) || strings.Contains(resp.body, `aria-pressed="true" title="dev"`))

	resp = app.htmx(http.MethodPost, "/todos/1/tasks/1/plan", url.Values{"day": {"none"}})
	is.True(strings.Contains(resp.body, "Utan datum") || strings.Contains(resp.body, ">Att göra<"))
	resp = app.htmx(http.MethodPost, "/todos/1/tasks/1/assign", url.Values{"assignee": {"0"}})
	is.True(!strings.Contains(resp.body, `class="task-assignee"`))

	is.Equal(app.htmx(http.MethodPost, "/todos/1/tasks/1/plan", url.Values{"day": {"someday"}}).status, http.StatusBadRequest)
	is.Equal(app.htmx(http.MethodPost, "/todos/1/tasks/1/assign", url.Values{"assignee": {"99"}}).status, http.StatusBadRequest)

	// A repeating task only moves its open occurrence and cannot lose its date.
	app.post("/todos/1/tasks/1", url.Values{"title": {"Ring rörmokaren"}, "planned_date": {today()}, "planned_time": {"08:30"},
		"repeat": {"week"}, "every": {"1"}, "from": {"schedule"}})
	app.htmx(http.MethodPost, "/todos/1/tasks/1/plan", url.Values{"day": {"tomorrow"}})
	task, err := app.store.Task(t.Context(), 1, 1, 1)
	is.NoErr(err)
	is.Equal(task.Planned.Date.String(), tomorrow())
	is.Equal(task.Planned.Clock(), "08:30")
	is.Equal(task.Scheduled.String(), today())
	is.Equal(app.htmx(http.MethodPost, "/todos/1/tasks/1/plan", url.Values{"day": {"none"}}).status, http.StatusBadRequest)
}

func TestNewTaskWithEverySetting(t *testing.T) {
	is := is.New(t)
	app := newTodoApp(t)
	is.True(strings.Contains(app.get("/todos/1").body, `data-advanced="/todos/1/tasks/new"`))

	page := app.get("/todos/1/tasks/new?title=Byt+d%C3%A4ck").body
	is.True(strings.Contains(page, `value="Byt däck"`))
	is.True(strings.Contains(page, `action="/todos/1/tasks"`))
	is.True(strings.Contains(page, "Lägg till"))
	is.True(!strings.Contains(page, "Ta bort uppgiften"))

	// Submitted as a boosted form, it goes back to the list.
	resp := app.do(http.MethodPost, "/todos/1/tasks", url.Values{
		"title": {"Byt däck"}, "planned_date": {tomorrow()}, "assignee": {"1"},
	}, map[string]string{"HX-Request": "true", "HX-Boosted": "true"})
	is.Equal(resp.status, http.StatusSeeOther)
	is.Equal(resp.header.Get("Location"), "/todos/1")
	is.True(strings.Contains(app.get("/todos/1").body, "Byt däck"))
}

func TestWeek(t *testing.T) {
	is := is.New(t)
	app := newTodoApp(t)
	in := func(days int) string { return time.Now().In(time.Local).AddDate(0, 0, days).Format("2006-01-02") }
	for _, title := range []string{"Ta ut soporna", "Boka däckbyte", "Gammal", "Utan datum"} {
		app.htmx(http.MethodPost, "/todos/1/tasks", url.Values{"title": {title}})
	}
	app.post("/todos/1/tasks/1", url.Values{"title": {"Ta ut soporna"}, "planned_date": {today()},
		"repeat": {"day"}, "every": {"2"}, "from": {"schedule"}})
	app.post("/todos/1/tasks/2", url.Values{"title": {"Boka däckbyte"}, "deadline_date": {in(3)}, "assignee": {"1"}})
	app.post("/todos/1/tasks/3", url.Values{"title": {"Gammal"}, "planned_date": {in(-2)}})

	is.True(strings.Contains(app.get("/").body, `href="/households/1/week"`))
	page := app.get("/households/1/week").body
	is.True(strings.Contains(page, "<h1>Veckan</h1>"))
	is.True(strings.Contains(page, "Försenat"))
	is.Equal(strings.Count(page, ">Ta ut soporna<"), 4)             // today, +2, +4 and +6
	is.Equal(strings.Count(page, `class="item task projected"`), 3) // all but the open one
	is.True(strings.Contains(page, ">Boka däckbyte<"))
	is.True(strings.Contains(page, "1 uppgift utan datum"))

	page = app.get("/households/1/week?mine=1").body
	is.True(strings.Contains(page, ">Boka däckbyte<"))
	is.True(!strings.Contains(page, ">Ta ut soporna<"))

	// Completing from the week view refreshes the week.
	resp := app.do(http.MethodPost, "/todos/1/tasks/2/done/0", nil, map[string]string{
		"HX-Request": "true", "HX-Current-URL": app.server.URL + "/households/1/week"})
	is.True(strings.HasPrefix(resp.body, `<div id="tasks" class="stack-lg week"`))
	is.True(!strings.Contains(resp.body, `<span class="name">Boka däckbyte</span>`))
}
