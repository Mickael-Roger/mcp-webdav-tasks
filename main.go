package main

import (
	"context"
	"crypto/rand"
	"fmt"
	"io"
	"log"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/emersion/go-ical"
	"github.com/emersion/go-webdav"
	"github.com/emersion/go-webdav/caldav"
	"github.com/mark3labs/mcp-go/mcp"
	"github.com/mark3labs/mcp-go/server"
)

type Config struct {
	Server   string
	Username string
	Password string
	Lists    []string
}

type App struct {
	webdavClient *webdav.Client
	caldavClient *caldav.Client
	config       *Config
}

func main() {
	requiredEnvVars := []struct {
		name  string
		value string
	}{
		{"MCP_WEBDAV_TASKS_SERVER", os.Getenv("MCP_WEBDAV_TASKS_SERVER")},
		{"MCP_WEBDAV_TASKS_USERNAME", os.Getenv("MCP_WEBDAV_TASKS_USERNAME")},
		{"MCP_WEBDAV_TASKS_PASSWORD", os.Getenv("MCP_WEBDAV_TASKS_PASSWORD")},
	}

	var missingVars []string
	for _, envVar := range requiredEnvVars {
		if envVar.value == "" {
			missingVars = append(missingVars, envVar.name)
		}
	}

	if len(missingVars) > 0 {
		log.Fatalf("Missing required environment variables: %v", missingVars)
	}

	config := Config{
		Server:   os.Getenv("MCP_WEBDAV_TASKS_SERVER"),
		Username: os.Getenv("MCP_WEBDAV_TASKS_USERNAME"),
		Password: os.Getenv("MCP_WEBDAV_TASKS_PASSWORD"),
	}

	listsEnv := os.Getenv("MCP_WEBDAV_TASKS_LISTS")
	if listsEnv != "" {
		lists := strings.Split(listsEnv, ",")
		for i, list := range lists {
			lists[i] = strings.TrimPrefix(strings.TrimSpace(list), "/")
		}
		config.Lists = lists
	}

	fmt.Println("Environment variables validated successfully")
	if len(config.Lists) > 0 {
		fmt.Printf("MCP_WEBDAV_TASKS_LISTS is set: %v\n", config.Lists)
	} else {
		fmt.Println("MCP_WEBDAV_TASKS_LISTS is not set (all lists will be handled)")
	}

	httpClient := &http.Client{}
	authClient := webdav.HTTPClientWithBasicAuth(httpClient, config.Username, config.Password)
	webdavClient, err := webdav.NewClient(authClient, config.Server)
	if err != nil {
		log.Fatalf("Failed to create WebDAV client: %v", err)
	}

	caldavClient, err := caldav.NewClient(authClient, config.Server)
	if err != nil {
		log.Fatalf("Failed to create CalDAV client: %v", err)
	}

	fmt.Println("Connecting to WebDAV server...")

	ctx := context.Background()
	principal, err := webdavClient.FindCurrentUserPrincipal(ctx)
	if err != nil {
		log.Fatalf("Failed to connect to WebDAV server: %v", err)
	}

	fmt.Println("Successfully connected to WebDAV server")
	fmt.Printf("Principal: %s\n", principal)

	app := &App{
		webdavClient: webdavClient,
		caldavClient: caldavClient,
		config:       &config,
	}

	s := server.NewMCPServer("mcp-webdav-tasks", "1.0.0", server.WithToolCapabilities(false))

	listListsTool := mcp.NewTool("list_lists",
		mcp.WithDescription("List all todo lists from CalDAV server"),
	)

	listTasksTool := mcp.NewTool("list_tasks",
		mcp.WithDescription("List all tasks from a specific todo list"),
		mcp.WithString("list_name",
			mcp.Required(),
			mcp.Description("Name of todo list to retrieve tasks from"),
		),
		mcp.WithBoolean("only_non_completed",
			mcp.Description("Return only non-completed tasks (tasks with status other than COMPLETED)"),
		),
	)

	createTaskTool := mcp.NewTool("create_task",
		mcp.WithDescription("Create a new task in a todo list"),
		mcp.WithString("list_name",
			mcp.Required(),
			mcp.Description("Name of todo list to add task to"),
		),
		mcp.WithString("summary",
			mcp.Required(),
			mcp.Description("Summary/description of the task"),
		),
		mcp.WithNumber("priority",
			mcp.Description("Task priority from 1 (highest) to 10 (lowest), 0 if not specified"),
		),
	)

	createListTool := mcp.NewTool("create_list",
		mcp.WithDescription("Create a new todo list"),
		mcp.WithString("list_name",
			mcp.Required(),
			mcp.Description("Name of the todo list to create"),
		),
	)

	markTaskCompleteTool := mcp.NewTool("mark_task_complete",
		mcp.WithDescription("Mark a task as completed"),
		mcp.WithString("list_name",
			mcp.Required(),
			mcp.Description("Name of todo list containing the task"),
		),
		mcp.WithString("task_uid",
			mcp.Required(),
			mcp.Description("UID of the task to mark as complete"),
		),
	)

	updateTaskTool := mcp.NewTool("update_task",
		mcp.WithDescription("Update a task (summary, priority, or both)"),
		mcp.WithString("list_name",
			mcp.Required(),
			mcp.Description("Name of todo list containing the task"),
		),
		mcp.WithString("task_uid",
			mcp.Required(),
			mcp.Description("UID of the task to update"),
		),
		mcp.WithString("summary",
			mcp.Description("New summary for the task"),
		),
		mcp.WithNumber("priority",
			mcp.Description("New priority for the task (1-10, 0 to remove priority)"),
		),
	)

	s.AddTool(listListsTool, app.listListsHandler)
	s.AddTool(listTasksTool, app.listTasksHandler)
	s.AddTool(createTaskTool, app.createTaskHandler)
	s.AddTool(createListTool, app.createListHandler)
	s.AddTool(markTaskCompleteTool, app.markTaskCompleteHandler)
	s.AddTool(updateTaskTool, app.updateTaskHandler)

	if err := server.ServeStdio(s); err != nil {
		log.Fatalf("Server error: %v", err)
	}
}

func (a *App) listListsHandler(ctx context.Context, request mcp.CallToolRequest) (*mcp.CallToolResult, error) {
	principal, err := a.webdavClient.FindCurrentUserPrincipal(ctx)
	if err != nil {
		return mcp.NewToolResultError(fmt.Sprintf("Failed to find principal: %v", err)), nil
	}

	calendarHomeSet, err := a.caldavClient.FindCalendarHomeSet(ctx, principal)
	if err != nil {
		return mcp.NewToolResultError(fmt.Sprintf("Failed to find calendar home set: %v", err)), nil
	}

	calendars, err := a.caldavClient.FindCalendars(ctx, calendarHomeSet)
	if err != nil {
		return mcp.NewToolResultError(fmt.Sprintf("Failed to find calendars: %v", err)), nil
	}

	var lists []string
	for _, cal := range calendars {
		listName := filepath.Base(cal.Path)
		supportedComponents := cal.SupportedComponentSet
		isTaskList := false
		for _, component := range supportedComponents {
			if component == "VTODO" {
				isTaskList = true
				break
			}
		}
		if isTaskList {
			if len(a.config.Lists) == 0 || contains(a.config.Lists, listName) {
				lists = append(lists, listName)
			}
		}
	}

	result := map[string]interface{}{
		"lists": lists,
	}

	return mcp.NewToolResultStructuredOnly(result), nil
}

func (a *App) listTasksHandler(ctx context.Context, request mcp.CallToolRequest) (*mcp.CallToolResult, error) {
	listName, err := request.RequireString("list_name")
	if err != nil {
		return mcp.NewToolResultError(fmt.Sprintf("list_name is required: %v", err)), nil
	}

	onlyNonCompleted := request.GetBool("only_non_completed", false)

	if len(a.config.Lists) > 0 && !contains(a.config.Lists, listName) {
		return mcp.NewToolResultError(fmt.Sprintf("List '%s' is not in the allowed lists: %v", listName, a.config.Lists)), nil
	}

	principal, err := a.webdavClient.FindCurrentUserPrincipal(ctx)
	if err != nil {
		return mcp.NewToolResultError(fmt.Sprintf("Failed to find principal: %v", err)), nil
	}

	calendarHomeSet, err := a.caldavClient.FindCalendarHomeSet(ctx, principal)
	if err != nil {
		return mcp.NewToolResultError(fmt.Sprintf("Failed to find calendar home set: %v", err)), nil
	}

	calendars, err := a.caldavClient.FindCalendars(ctx, calendarHomeSet)
	if err != nil {
		return mcp.NewToolResultError(fmt.Sprintf("Failed to find calendars: %v", err)), nil
	}

	var targetCalendar *caldav.Calendar
	for _, cal := range calendars {
		calName := filepath.Base(cal.Path)
		if calName == listName {
			targetCalendar = &cal
			break
		}
	}

	if targetCalendar == nil {
		return mcp.NewToolResultError(fmt.Sprintf("List '%s' not found", listName)), nil
	}

	listPath := targetCalendar.Path
	files, err := a.webdavClient.ReadDir(ctx, listPath, false)
	if err != nil {
		return mcp.NewToolResultError(fmt.Sprintf("Failed to list tasks in list '%s': %v", listName, err)), nil
	}

	tasks := make([]map[string]interface{}, 0)
	for _, file := range files {
		if !file.IsDir {
			taskContent, err := a.readTaskContent(ctx, listPath, file.Path)
			if err != nil {
				continue
			}
			task := a.parseTask(taskContent)
			if task != nil {
				if onlyNonCompleted && task["status"] == "COMPLETED" {
					continue
				}
				tasks = append(tasks, task)
			}
		}
	}

	result := map[string]interface{}{
		"list_name": listName,
		"tasks":     tasks,
	}

	return mcp.NewToolResultStructuredOnly(result), nil
}

func (a *App) parseTask(content string) map[string]interface{} {
	decoder := ical.NewDecoder(strings.NewReader(content))

	cal, err := decoder.Decode()
	if err != nil {
		return nil
	}

	for _, component := range cal.Children {
		if component.Name == ical.CompToDo {
			uid, _ := component.Props.Text(ical.PropUID)
			summary, _ := component.Props.Text(ical.PropSummary)
			status, _ := component.Props.Text(ical.PropStatus)
			priority := 0
			if p := component.Props.Get(ical.PropPriority); p != nil {
				if pi, err := p.Int(); err == nil {
					priority = pi
				}
			}

			return map[string]interface{}{
				"uid":      uid,
				"summary":  summary,
				"status":   status,
				"priority": priority,
			}
		}
	}

	return nil
}

func (a *App) readTaskContent(ctx context.Context, listPath, taskPath string) (string, error) {
	reader, err := a.webdavClient.Open(ctx, taskPath)
	if err != nil {
		return "", err
	}
	defer reader.Close()

	content, err := io.ReadAll(reader)
	if err != nil {
		return "", err
	}

	return string(content), nil
}

func contains(slice []string, item string) bool {
	for _, s := range slice {
		if s == item {
			return true
		}
	}
	return false
}

func (a *App) createTaskHandler(ctx context.Context, request mcp.CallToolRequest) (*mcp.CallToolResult, error) {
	listName, err := request.RequireString("list_name")
	if err != nil {
		return mcp.NewToolResultError(fmt.Sprintf("list_name is required: %v", err)), nil
	}

	summary, err := request.RequireString("summary")
	if err != nil {
		return mcp.NewToolResultError(fmt.Sprintf("summary is required: %v", err)), nil
	}

	priority := request.GetInt("priority", 0)
	if priority < 0 || priority > 10 {
		return mcp.NewToolResultError("priority must be between 0 and 10"), nil
	}

	principal, err := a.webdavClient.FindCurrentUserPrincipal(ctx)
	if err != nil {
		return mcp.NewToolResultError(fmt.Sprintf("Failed to find principal: %v", err)), nil
	}

	calendarHomeSet, err := a.caldavClient.FindCalendarHomeSet(ctx, principal)
	if err != nil {
		return mcp.NewToolResultError(fmt.Sprintf("Failed to find calendar home set: %v", err)), nil
	}

	calendars, err := a.caldavClient.FindCalendars(ctx, calendarHomeSet)
	if err != nil {
		return mcp.NewToolResultError(fmt.Sprintf("Failed to find calendars: %v", err)), nil
	}

	var targetCalendar *caldav.Calendar
	for _, cal := range calendars {
		calName := filepath.Base(cal.Path)
		if calName == listName {
			targetCalendar = &cal
			break
		}
	}

	if targetCalendar == nil {
		return mcp.NewToolResultError(fmt.Sprintf("List '%s' not found", listName)), nil
	}

	uid := a.generateUID()
	taskPath := targetCalendar.Path + uid + ".ics"

	cal := a.createTaskCalendar(uid, summary, priority)
	_, err = a.caldavClient.PutCalendarObject(ctx, taskPath, cal)
	if err != nil {
		return mcp.NewToolResultError(fmt.Sprintf("Failed to create task: %v", err)), nil
	}

	result := map[string]interface{}{
		"list_name": listName,
		"task_uid":  uid,
		"summary":   summary,
		"priority":  priority,
	}

	return mcp.NewToolResultStructuredOnly(result), nil
}

func (a *App) createListHandler(ctx context.Context, request mcp.CallToolRequest) (*mcp.CallToolResult, error) {
	listName, err := request.RequireString("list_name")
	if err != nil {
		return mcp.NewToolResultError(fmt.Sprintf("list_name is required: %v", err)), nil
	}

	listName = strings.TrimPrefix(strings.TrimSpace(listName), "/")

	principal, err := a.webdavClient.FindCurrentUserPrincipal(ctx)
	if err != nil {
		return mcp.NewToolResultError(fmt.Sprintf("Failed to find principal: %v", err)), nil
	}

	calendarHomeSet, err := a.caldavClient.FindCalendarHomeSet(ctx, principal)
	if err != nil {
		return mcp.NewToolResultError(fmt.Sprintf("Failed to find calendar home set: %v", err)), nil
	}

	calendarPath := strings.TrimSuffix(calendarHomeSet, "/") + "/" + listName + "/"

	err = a.webdavClient.Mkdir(ctx, calendarPath)
	if err != nil {
		return mcp.NewToolResultError(fmt.Sprintf("Failed to create list '%s': %v", listName, err)), nil
	}

	result := map[string]interface{}{
		"list_name": listName,
		"message":   fmt.Sprintf("Successfully created list '%s'", listName),
	}

	return mcp.NewToolResultStructuredOnly(result), nil
}

func (a *App) markTaskCompleteHandler(ctx context.Context, request mcp.CallToolRequest) (*mcp.CallToolResult, error) {
	listName, err := request.RequireString("list_name")
	if err != nil {
		return mcp.NewToolResultError(fmt.Sprintf("list_name is required: %v", err)), nil
	}

	taskUID, err := request.RequireString("task_uid")
	if err != nil {
		return mcp.NewToolResultError(fmt.Sprintf("task_uid is required: %v", err)), nil
	}

	principal, err := a.webdavClient.FindCurrentUserPrincipal(ctx)
	if err != nil {
		return mcp.NewToolResultError(fmt.Sprintf("Failed to find principal: %v", err)), nil
	}

	calendarHomeSet, err := a.caldavClient.FindCalendarHomeSet(ctx, principal)
	if err != nil {
		return mcp.NewToolResultError(fmt.Sprintf("Failed to find calendar home set: %v", err)), nil
	}

	calendars, err := a.caldavClient.FindCalendars(ctx, calendarHomeSet)
	if err != nil {
		return mcp.NewToolResultError(fmt.Sprintf("Failed to find calendars: %v", err)), nil
	}

	var targetCalendar *caldav.Calendar
	for _, cal := range calendars {
		calName := filepath.Base(cal.Path)
		if calName == listName {
			targetCalendar = &cal
			break
		}
	}

	if targetCalendar == nil {
		return mcp.NewToolResultError(fmt.Sprintf("List '%s' not found", listName)), nil
	}

	taskPath := targetCalendar.Path + taskUID + ".ics"

	calObj, err := a.caldavClient.GetCalendarObject(ctx, taskPath)
	if err != nil {
		return mcp.NewToolResultError(fmt.Sprintf("Failed to read task: %v", err)), nil
	}

	for _, component := range calObj.Data.Children {
		if component.Name == ical.CompToDo {
			component.Props.SetText(ical.PropStatus, "COMPLETED")
			component.Props.SetText(ical.PropCompleted, time.Now().Format("20060102T150405Z"))
			break
		}
	}

	_, err = a.caldavClient.PutCalendarObject(ctx, taskPath, calObj.Data)
	if err != nil {
		return mcp.NewToolResultError(fmt.Sprintf("Failed to update task: %v", err)), nil
	}

	result := map[string]interface{}{
		"list_name": listName,
		"task_uid":  taskUID,
		"status":    "COMPLETED",
	}

	return mcp.NewToolResultStructuredOnly(result), nil
}

func (a *App) updateTaskHandler(ctx context.Context, request mcp.CallToolRequest) (*mcp.CallToolResult, error) {
	listName, err := request.RequireString("list_name")
	if err != nil {
		return mcp.NewToolResultError(fmt.Sprintf("list_name is required: %v", err)), nil
	}

	taskUID, err := request.RequireString("task_uid")
	if err != nil {
		return mcp.NewToolResultError(fmt.Sprintf("task_uid is required: %v", err)), nil
	}

	summary := request.GetString("summary", "")
	priority := request.GetInt("priority", -1)

	if summary == "" && priority == -1 {
		return mcp.NewToolResultError("At least one of 'summary' or 'priority' must be specified"), nil
	}

	if priority != -1 && (priority < 0 || priority > 10) {
		return mcp.NewToolResultError("priority must be between 0 and 10"), nil
	}

	principal, err := a.webdavClient.FindCurrentUserPrincipal(ctx)
	if err != nil {
		return mcp.NewToolResultError(fmt.Sprintf("Failed to find principal: %v", err)), nil
	}

	calendarHomeSet, err := a.caldavClient.FindCalendarHomeSet(ctx, principal)
	if err != nil {
		return mcp.NewToolResultError(fmt.Sprintf("Failed to find calendar home set: %v", err)), nil
	}

	calendars, err := a.caldavClient.FindCalendars(ctx, calendarHomeSet)
	if err != nil {
		return mcp.NewToolResultError(fmt.Sprintf("Failed to find calendars: %v", err)), nil
	}

	var targetCalendar *caldav.Calendar
	for _, cal := range calendars {
		calName := filepath.Base(cal.Path)
		if calName == listName {
			targetCalendar = &cal
			break
		}
	}

	if targetCalendar == nil {
		return mcp.NewToolResultError(fmt.Sprintf("List '%s' not found", listName)), nil
	}

	taskPath := targetCalendar.Path + taskUID + ".ics"

	calObj, err := a.caldavClient.GetCalendarObject(ctx, taskPath)
	if err != nil {
		return mcp.NewToolResultError(fmt.Sprintf("Failed to read task: %v", err)), nil
	}

	for _, component := range calObj.Data.Children {
		if component.Name == ical.CompToDo {
			if summary != "" {
				component.Props.SetText(ical.PropSummary, summary)
			}
			if priority != -1 {
				if priority > 0 {
					if priority > 9 {
						priority = 9
					}
					component.Props.SetText(ical.PropPriority, fmt.Sprintf("%d", priority))
				} else {
					delete(component.Props, ical.PropPriority)
				}
			}
			break
		}
	}

	_, err = a.caldavClient.PutCalendarObject(ctx, taskPath, calObj.Data)
	if err != nil {
		return mcp.NewToolResultError(fmt.Sprintf("Failed to update task: %v", err)), nil
	}

	result := map[string]interface{}{
		"list_name": listName,
		"task_uid":  taskUID,
		"summary":   summary,
		"priority":  priority,
	}

	return mcp.NewToolResultStructuredOnly(result), nil
}

func (a *App) generateUID() string {
	b := make([]byte, 16)
	rand.Read(b)
	uid := fmt.Sprintf("%x-%x-%x-%x-%x", b[0:4], b[4:6], b[6:8], b[8:10], b[10:16])
	domain := strings.TrimPrefix(strings.TrimSuffix(a.config.Server, "/"), "https://")
	domain = strings.TrimPrefix(domain, "http://")
	if idx := strings.Index(domain, "/"); idx != -1 {
		domain = domain[:idx]
	}
	return uid + "@" + domain
}

func (a *App) createTaskCalendar(uid, summary string, priority int) *ical.Calendar {
	cal := ical.NewCalendar()
	cal.Props.SetText(ical.PropVersion, "2.0")
	cal.Props.SetText(ical.PropProductID, "-//mcp-webdav-tasks//NONSGML v1.0//EN")
	cal.Props.SetDateTime(ical.PropDateTimeStamp, time.Now())

	todo := ical.NewComponent(ical.CompToDo)
	todo.Props.SetText(ical.PropUID, uid)
	todo.Props.SetText(ical.PropSummary, summary)
	todo.Props.SetText(ical.PropStatus, "NEEDS-ACTION")
	todo.Props.SetDateTime(ical.PropDateTimeStamp, time.Now())
	todo.Props.SetDateTime(ical.PropCreated, time.Now())
	if priority > 0 {
		if priority > 9 {
			priority = 9
		}
		todo.Props.SetText(ical.PropPriority, fmt.Sprintf("%d", priority))
	}

	cal.Children = append(cal.Children, todo)

	return cal
}
