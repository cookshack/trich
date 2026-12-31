import { Plugin } from "@opencode/plugin"

// A read-only primary agent under its own id, so it does not share the
// built-in plan agent's permission carve-out for ~/.opencode/plan. Mode
// reminders use agent instructions (like the built-in plan plugin) instead
// of synthetic user messages: the core instruction state renders them as
// system updates, handles switching in and away, and survives compaction and
// reverts without racing on session events.
const ID = "planner"

const ENTER = `You are in Planner mode. Discuss the plan with the user directly in the conversation. You may not create or update any files.

Do not modify any other files or ask a subagent to do so.

You remain in Planner mode until the user switches agents. If the user asks you to implement changes, do not do so. Tell them they need to switch to the build agent.`

// Cancelling the old restriction matters as much as saying what the agent MAY
// now do: after a switch the model tends to stay timid.
const LEAVE = `You are NO LONGER in Planner mode. The previous Planner restrictions no longer apply. Any Planner mode instructions from earlier in this conversation are no longer active. Follow the selected agent's instructions and permissions; as the build agent you are permitted to make file changes, run shell commands and use your tools as needed.`

const WRITE_TOOLS = new Set([ "edit", "write", "patch" ])

export default Plugin.define({
  id: ID,
  setup: async (ctx) => {
    await ctx.agent.transform((editor) => {
      editor.update(ID, (agent) => {
        agent.name = "Planner"
        agent.description = "Read-only agent for exploring the codebase and planning work before implementation."
        agent.mode = "primary"
        agent.instructions = { selected: ENTER, unselected: LEAVE }
        agent.permissions.push(
          { action: "question", resource: "*", effect: "allow" },
          { action: "edit", resource: "*", effect: "deny" },
          // Plan denies the general subagent (v1's task.general: deny) so the
          // planner cannot hand a write to a delegate and bypass the deny above.
          { action: "subagent", resource: "general", effect: "deny" }
        )
      })
    })

    // A rule-based deny short-circuits before the permission.evaluate hook runs,
    // so the model would only be told "Permission denied: edit". Name the way
    // out instead, in plan's phrasing. Plan does this from execute.after and
    // builds a ToolFailure; execute.before needs no @opencode/ai import and
    // pre-empts the permission denial entirely.
    await ctx.tool.hook("execute.before", (event) => {
      if (event.agent !== ID) return
      if (!WRITE_TOOLS.has(event.tool)) return

      throw new Error("Cannot use " + event.tool + " to modify files: the "
                      + "Planner agent is read-only. Ask the user to switch to "
                      + "the build agent if they want this written.")
    })
  },
})
