# MCP WebDAV Tasks

A Model Context Protocol (MCP) server that manages todo lists and tasks from a remote CalDAV server.

## Installation

### Prerequisites

- Go 1.21 or higher
- A CalDAV server with authentication (e.g., Zimbra, Nextcloud, etc.)

### Build from source

```bash
git clone https://github.com/Mickael-Roger/mcp-webdav-tasks.git
cd mcp-webdav-tasks
go build -o mcp-webdav-tasks
```

## Usage

### Environment Variables

The following environment variables are required:

| Variable | Description | Required |
|----------|-------------|----------|
| `MCP_WEBDAV_TASKS_SERVER` | URL of your CalDAV server (e.g., `https://zimbra1.mail.ovh.net/dav/your-email/`) | Yes |
| `MCP_WEBDAV_TASKS_USERNAME` | Username for CalDAV authentication | Yes |
| `MCP_WEBDAV_TASKS_PASSWORD` | Password for CalDAV authentication | Yes |
| `MCP_WEBDAV_TASKS_LISTS` | Comma-separated list of todo list names to manage (optional) | No |

**Note**: When `MCP_WEBDAV_TASKS_LISTS` is not set, the MCP will manage all todo lists on the CalDAV server. When set, only the specified lists will be managed.

### Running the MCP Server

```bash
export MCP_WEBDAV_TASKS_SERVER="https://your-caldav-server.com/dav/your-email/"
export MCP_WEBDAV_TASKS_USERNAME="your-username"
export MCP_WEBDAV_TASKS_PASSWORD="your-password"

./mcp-webdav-tasks
```

### MCP Tools

Once connected, the server exposes the following tools:

- **List lists** - Retrieve all todo lists from CalDAV server
  - Returns JSON: `{"lists": ["list1", "list2", ...]}`
- **List tasks** - Retrieve all tasks belonging to a specific list
  - Parameters: 
    - `list_name` (string, required): Name of todo list to retrieve tasks from
    - `only_non_completed` (boolean, optional): Return only non-completed tasks (tasks with status other than COMPLETED)
  - Returns JSON: `{"list_name": "list1", "tasks": [{"uid": "...", "summary": "...", "status": "...", "priority": 0}, ...]}`
- **Create task** - Create a new task in a todo list
  - Parameters:
    - `list_name` (string, required): Name of todo list to add task to
    - `summary` (string, required): Summary/description of the task
    - `priority` (number, optional): Task priority from 1 (highest) to 10 (lowest), 0 if not specified
  - Returns JSON: `{"list_name": "list1", "task_uid": "...", "summary": "...", "priority": 0}`
- **Create list** - Create a new todo list
  - Parameters:
    - `list_name` (string, required): Name of the todo list to create
  - Returns JSON: `{"list_name": "list1", "message": "Successfully created list 'list1'"}`
- **Mark task complete** - Mark a task as completed
  - Parameters:
    - `list_name` (string, required): Name of todo list containing the task
    - `task_uid` (string, required): UID of the task to mark as complete
  - Returns JSON: `{"list_name": "list1", "task_uid": "...", "status": "COMPLETED"}`
- **Update task** - Update a task's summary and/or priority
  - Parameters:
    - `list_name` (string, required): Name of todo list containing the task
    - `task_uid` (string, required): UID of the task to update
    - `summary` (string, optional): New summary for the task
    - `priority` (number, optional): New priority for the task (1-10, 0 to remove priority)
  - At least one of `summary` or `priority` must be specified
  - Returns JSON: `{"list_name": "list1", "task_uid": "...", "summary": "...", "priority": 0}`

### Using with MCP Client

This MCP server works in stdio mode and can be used with any MCP-compatible client. Refer to your client's documentation on how to configure stdio-based MCP servers.

### Testing

To test the MCP server, you can use the MCP Inspector tool:

```bash
# Install the MCP Inspector
npm install -g @modelcontextprotocol/inspector

# Run the inspector with your binary
export MCP_WEBDAV_TASKS_SERVER="https://your-caldav-server.com/dav/your-email/"
export MCP_WEBDAV_TASKS_USERNAME="your-username"
export MCP_WEBDAV_TASKS_PASSWORD="your-password"

npx @modelcontextprotocol/inspector ./mcp-webdav-tasks
```

Select "STDIO" transport type and click "Connect". Once connected, go to the Tools section to test the available tools.
