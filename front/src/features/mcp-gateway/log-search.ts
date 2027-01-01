import { MCPGatewayCallResult as Result } from '@/gen/agents/v1/mcp_gateway_pb'
import { isoTime } from './time-input'

/** How a call ended, by the name the address of the log uses. */
export const CALL_RESULTS = {
  success: {
    value: Result.MCP_GATEWAY_CALL_RESULT_SUCCESS,
    label: 'Success',
    className: 'bg-success-muted text-success-foreground',
  },
  tool_error: {
    value: Result.MCP_GATEWAY_CALL_RESULT_TOOL_ERROR,
    label: 'Tool error',
    className: 'bg-danger-muted text-danger-foreground',
  },
  upstream_failure: {
    value: Result.MCP_GATEWAY_CALL_RESULT_UPSTREAM_FAILURE,
    label: 'Upstream failure',
    className: 'bg-danger-muted text-danger-foreground',
  },
  denied: {
    value: Result.MCP_GATEWAY_CALL_RESULT_DENIED,
    label: 'Denied',
    className: 'bg-warning-muted text-warning-foreground',
  },
  input_required: {
    value: Result.MCP_GATEWAY_CALL_RESULT_INPUT_REQUIRED,
    label: 'Input required',
    className: 'bg-muted text-muted-foreground',
  },
  interrupted: {
    value: Result.MCP_GATEWAY_CALL_RESULT_INTERRUPTED,
    label: 'Interrupted',
    className: 'bg-muted text-muted-foreground',
  },
}

export type CallResultName = keyof typeof CALL_RESULTS

export const CALL_RESULT_NAMES = Object.keys(CALL_RESULTS) as CallResultName[]

/** The filters of the log as its address holds them. Times are ISO times. */
export interface LogSearch {
  key?: string
  server?: string
  tool?: string
  result?: CallResultName
  from?: string
  to?: string
}

// The router reads ?tool=42 as a number.
function text(value: unknown): string | undefined {
  return typeof value === 'number' || typeof value === 'string'
    ? String(value) || undefined
    : undefined
}

/** Reads the filters from the address, without those that make no sense. */
export function parseLogSearch(search: Record<string, unknown>): LogSearch {
  return {
    key: text(search.key),
    server: text(search.server),
    tool: text(search.tool),
    result: CALL_RESULT_NAMES.find((name) => name === search.result),
    from: isoTime(text(search.from) ?? ''),
    to: isoTime(text(search.to) ?? ''),
  }
}
