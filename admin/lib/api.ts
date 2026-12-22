import axios, { AxiosError } from "axios";

const API_BASE = process.env.NEXT_PUBLIC_API_URL || "http://localhost:8080/api";
const TOKEN_KEY = "moorctl_token";

export function getToken(): string {
  if (typeof window === "undefined") return "";
  return localStorage.getItem(TOKEN_KEY) || "";
}

export function setToken(token: string) {
  if (typeof window === "undefined") return;
  localStorage.setItem(TOKEN_KEY, token);
}

export function clearToken() {
  if (typeof window === "undefined") return;
  localStorage.removeItem(TOKEN_KEY);
}

export const api = axios.create({ baseURL: API_BASE, timeout: 180000 });

api.interceptors.request.use((config) => {
  const token = getToken();
  if (token) {
    config.headers.Authorization = `Bearer ${token}`;
  }
  return config;
});

api.interceptors.response.use(
  (response) => response,
  (error: AxiosError) => {
    const status = error.response?.status;
    const url = error.config?.url || "";
    if (status === 401 && !url.includes("/auth/login")) {
      clearToken();
      if (typeof window !== "undefined") {
        window.dispatchEvent(new Event("moorctl:session-expired"));
      }
    }
    return Promise.reject(error);
  },
);

// ── Auth and operators ──────────────────────────────────────────────────────

export interface User {
  id: string;
  email: string;
  first_name: string;
  last_name: string;
  is_active: boolean;
  is_super_admin: boolean;
  console_permissions: string[];
}

export interface OrgInfo {
  id: string;
  name: string;
  slug: string;
}

export interface OrgMembership {
  id: string;
  name: string;
  slug: string;
  is_super_admin: boolean;
  is_active: boolean;
}

export interface LoginResponse {
  token: string;
  expires_at: string;
  user: User;
  org: OrgInfo;
  orgs: OrgMembership[];
}

export interface SignupInput {
  email: string;
  password: string;
  first_name?: string;
  last_name?: string;
  org_name: string;
}

export interface OperatorInput {
  email?: string;
  first_name?: string;
  last_name?: string;
  password?: string;
  is_super_admin?: boolean;
  console_permissions?: string[];
}

export interface OperatorUpdateInput {
  first_name?: string;
  last_name?: string;
  password?: string;
  is_active?: boolean;
  console_permissions?: string[];
}

// ── Control plane ───────────────────────────────────────────────────────────

export interface ControlPlaneStage {
  key: string;
  index: number;
  name: string;
  label: string;
  description: string;
  span_match: string[];
}

export interface ControlPlaneAIPermission {
  key: string;
  label: string;
  description: string;
  group: string;
  risk: "low" | "medium" | "high" | "critical";
  external: boolean;
  requires: string[];
}

export interface ControlPlaneAutonomyLevel {
  key: string;
  label: string;
  description: string;
  requirement: string;
  super_admin_only: boolean;
}

export interface ControlPlaneOrchestrationMode { key: string; label: string; description: string; }
export interface ControlPlaneBlockType { key: string; label: string; description: string; }
export interface ControlPlaneConsoleTab { key: string; label: string; description: string; }

export interface ControlPlaneGuardrails {
  require_human_approval: boolean;
  allowed_channels: string[];
  max_actions_per_day: number;
}

export interface ControlPlaneGuardrailsInput {
  require_human_approval?: boolean;
  allowed_channels?: string[];
  max_actions_per_day?: number;
}

export interface RuntimeToolSummary {
  name: string;
  description: string;
  required_permissions: string[];
  source?: "builtin" | "http" | "mcp" | string;
}

// Connected runtime tools from the Tool Registry: operator-defined HTTP tools
// and remote MCP servers. Header values are write-only; only names are listed.
export interface CustomTool {
  id: string;
  name: string;
  description: string;
  method: "GET" | "POST";
  url: string;
  header_names: string[];
  has_headers: boolean;
  parameters: Record<string, unknown>;
  required_permissions: string[];
  timeout_ms: number;
  status: "active" | "disabled";
  last_tested_at: string | null;
  last_error: string;
  created_at: string;
  updated_at: string;
}

export interface CustomToolInput {
  name?: string;
  description?: string;
  method?: "GET" | "POST";
  url?: string;
  headers?: Record<string, string>;
  parameters?: Record<string, unknown>;
  required_permissions?: string[];
  timeout_ms?: number;
  status?: "active" | "disabled";
}

export interface CustomToolTestResult {
  ok: boolean;
  result: string;
  error: string;
  duration_ms: number;
  tool?: CustomTool;
}

export interface MCPTool {
  name: string;
  exposed_name: string;
  description: string;
  input_schema: Record<string, unknown>;
  enabled: boolean;
}

export interface MCPServer {
  id: string;
  name: string;
  slug: string;
  url: string;
  header_names: string[];
  has_headers: boolean;
  required_permissions: string[];
  status: "connected" | "error" | "disabled";
  tools: MCPTool[];
  protocol_version: string;
  server_info: Record<string, unknown>;
  last_refreshed_at: string | null;
  last_error: string;
  created_at: string;
  updated_at: string;
}

export interface MCPServerInput {
  name?: string;
  slug?: string;
  url?: string;
  headers?: Record<string, string>;
  required_permissions?: string[];
  enabled_tools?: string[];
  status?: "connected" | "disabled";
}

export interface ConnectedTools {
  custom_tools: CustomTool[];
  mcp_servers: MCPServer[];
}

export interface RuntimeIdentity {
  name: string;
  provider: string;
  model: string;
  prompt_version: string;
  tools: RuntimeToolSummary[];
  runtime_capabilities: string[];
  memory_scopes: string[];
  llm_configured: boolean;
  connection_id?: string;
  connection_name?: string;
  providers_count: number;
  from_environment: boolean;
}

// Model provider connections configured from the console. API keys are
// write-only: responses only expose has_api_key and a masked hint.
export type ProviderKind = "openai-compatible" | "anthropic";

export type ProviderHealth = "unknown" | "healthy" | "unhealthy";

export interface ProviderConnection {
  id: string;
  name: string;
  kind: ProviderKind;
  base_url: string;
  has_api_key: boolean;
  api_key_hint: string;
  models: string[];
  default_model: string;
  is_default: boolean;
  health_status: ProviderHealth;
  health_error: string;
  last_checked_at: string | null;
  created_at: string;
  updated_at: string;
}

export interface ProviderConnectionInput {
  name?: string;
  kind?: string;
  base_url?: string;
  api_key?: string;
  clear_api_key?: boolean;
  models?: string[];
  default_model?: string;
  is_default?: boolean;
  /** Best-effort: fetch models from the provider when none are supplied. */
  auto_discover?: boolean;
}

export type ChannelProvider = "photon";
export type ChannelStatus = "configured" | "disabled";

export interface ChannelConnection {
  id: string;
  provider: ChannelProvider;
  name: string;
  status: ChannelStatus;
  project_id: string;
  has_api_key: boolean;
  api_key_hint: string;
  has_webhook_secret: boolean;
  webhook_secret_hint: string;
  webhook_url: string;
  default_sender_id: string;
  capabilities: string[];
  is_default: boolean;
  last_event_at: string | null;
  last_error: string;
  created_at: string;
  updated_at: string;
}

export interface ChannelInput {
  provider?: string;
  name?: string;
  project_id?: string;
  api_key?: string;
  webhook_secret?: string;
  clear_webhook_secret?: boolean;
  default_sender_id?: string;
  capabilities?: string[];
  is_default?: boolean;
  status?: string;
}

export interface PlaybookStep {
  id: string;
  type: "agent" | "send_message" | "wait";
  label?: string;
  agent_key?: string;
  agent_id?: string;
  prompt?: string;
  body?: string;
  approval_required?: boolean;
  seconds?: number;
}

export interface Playbook {
  id: string;
  key: string;
  name: string;
  description: string;
  template_key: string;
  vertical: string;
  status: "active" | "paused";
  trigger_type: "inbound_message" | "contact_added" | "manual";
  trigger_config: { keyword?: string; channel_id?: string };
  steps: PlaybookStep[];
  created_at: string;
  updated_at: string;
}

export interface PlaybookRun {
  id: string;
  playbook_id: string;
  playbook_name: string;
  trigger_type: string;
  status: "queued" | "running" | "waiting" | "succeeded" | "failed" | "cancelled";
  contact_id: string;
  contact_name: string;
  contact_phone: string;
  conversation_id: string;
  message_id: string;
  steps: PlaybookStep[];
  context: Record<string, unknown>;
  current_step: number;
  step_count: number;
  next_run_at: string | null;
  error: string;
  started_at: string | null;
  finished_at: string | null;
  created_at: string;
  updated_at: string;
}

export interface PlaybookTemplate {
  key: string;
  name: string;
  description: string;
  vertical: string;
  trigger_type: string;
  agents: string[];
  steps: string[];
  installed: boolean;
}

export interface PlaybookSetupStatus {
  providers: number;
  channels: number;
  contacts: number;
  agents: number;
  playbooks: number;
  active_playbooks: number;
}

export interface PlaybookInput {
  key?: string;
  name?: string;
  description?: string;
  status?: string;
  trigger_type?: string;
  trigger_config?: Record<string, unknown>;
  steps?: PlaybookStep[];
}

export type ConsentStatus = "subscribed" | "pending" | "unsubscribed";
export type MessagePlatform = "imessage" | "sms" | "whatsapp" | "telegram" | "email";

export interface Contact {
  id: string;
  name: string;
  phone: string;
  email: string;
  tags: string[];
  notes: string;
  consent_status: ConsentStatus;
  consent_source: string;
  consent_at: string | null;
  timezone: string;
  is_active: boolean;
  created_at: string;
  updated_at: string;
}

export interface ContactInput {
  name?: string;
  phone?: string;
  email?: string;
  tags?: string[];
  notes?: string;
  consent_status?: string;
  consent_source?: string;
  timezone?: string;
  is_active?: boolean;
}

export interface Conversation {
  id: string;
  contact_id: string;
  contact_name: string;
  contact_phone: string;
  channel_connection_id: string;
  channel_name: string;
  platform: MessagePlatform;
  external_space_id: string;
  provider_sender_id: string;
  status: "open" | "paused" | "closed";
  automation_paused: boolean;
  last_message_at: string | null;
  last_inbound_at: string | null;
  last_message_preview: string;
  last_message_direction: string;
  created_at: string;
  updated_at: string;
}

export interface Message {
  id: string;
  conversation_id: string;
  contact_id: string;
  channel_connection_id: string;
  direction: "inbound" | "outbound";
  status: string;
  body: string;
  platform: MessagePlatform;
  provider_message_id: string;
  from_handle: string;
  to_handle: string;
  agent_id: string;
  agent_name: string;
  trace_id: string;
  approval_id: string;
  error: string;
  sent_at: string | null;
  delivered_at: string | null;
  created_at: string;
  updated_at: string;
}

export interface MessageApproval {
  id: string;
  conversation_id: string;
  contact_id: string;
  contact_name: string;
  contact_phone: string;
  channel_connection_id: string;
  agent_id: string;
  agent_name: string;
  trace_id: string;
  to_handle: string;
  platform: MessagePlatform;
  body: string;
  status: "pending" | "approved" | "rejected" | "sent" | "failed" | "cancelled";
  reason: string;
  message_id: string;
  decided_by: string;
  decided_at: string | null;
  created_at: string;
  updated_at: string;
}

export interface LocalProviderCandidate {
  preset: string;
  name: string;
  kind: string;
  base_url: string;
  models: string[];
  default_model: string;
  already_connected: boolean;
}

export interface OpenRouterExchangeInput {
  code: string;
  code_verifier: string;
}

export interface EnvFallbackInfo {
  configured: boolean;
  kind: string;
  base_url: string;
  model: string;
  has_api_key: boolean;
}

export interface ProvidersResponse {
  providers: ProviderConnection[];
  env_fallback: EnvFallbackInfo;
}

export interface DiscoverModelsInput {
  provider_id?: string;
  kind?: string;
  base_url?: string;
  api_key?: string;
}

export interface ControlPlaneSkill {
  id: string;
  key: string;
  name: string;
  description: string;
  category: string;
  stage: string;
  risk_level: "low" | "medium" | "high" | "critical";
  required_permissions: string[];
  tool_names: string[];
  external_side_effect: boolean;
  requires_approval: boolean;
  builtin: boolean;
  status: "active" | "disabled";
  created_at: string;
  updated_at: string;
}

export interface ControlPlaneSkillView extends ControlPlaneSkill {
  stage_label: string;
  agent_count: number;
}

export interface ControlPlaneSkillInput {
  key?: string;
  name?: string;
  description?: string;
  category?: string;
  stage?: string;
  risk_level?: string;
  required_permissions?: string[];
  tool_names?: string[];
  external_side_effect?: boolean;
  requires_approval?: boolean;
  status?: string;
}

export interface ControlPlaneSkillAssessment {
  key: string;
  name: string;
  stage: string;
  risk_level: string;
  status: string;
  attached: boolean;
  satisfied: boolean;
  missing_permissions: string[];
  external_side_effect: boolean;
  requires_approval: boolean;
}

export type ControlPlaneStatus = "draft" | "active" | "paused" | "archived";

export interface ControlPlaneAgent {
  id: string;
  key: string;
  name: string;
  description: string;
  role: string;
  instructions: string;
  model: string;
  status: ControlPlaneStatus;
  autonomy: string;
  permissions: string[];
  skills: string[];
  guardrails: ControlPlaneGuardrails;
  created_by: string | null;
  updated_by: string | null;
  created_at: string;
  updated_at: string;
}

export interface ControlPlaneAgentView extends ControlPlaneAgent {
  effective_permissions: string[];
  skill_details: ControlPlaneSkillAssessment[];
  effective_skills: string[];
  issues: string[];
}

export interface ControlPlaneAgentInput {
  key?: string;
  name?: string;
  description?: string;
  role?: string;
  instructions?: string;
  model?: string;
  autonomy?: string;
  permissions?: string[];
  skills?: string[];
  guardrails?: ControlPlaneGuardrailsInput;
  workflow_id?: string;
  add_to_workflow?: boolean;
  block_stage?: string;
  block_label?: string;
  change_note?: string;
}

export interface ControlPlaneTeamMemberInput {
  agent_id: string;
  role?: string;
  stage: string;
  handoff_rule?: string;
}

export interface ControlPlaneTeamMemberView {
  agent_id: string;
  agent_key: string;
  agent_name: string;
  agent_status: string;
  agent_autonomy: string;
  role: string;
  stage: string;
  handoff_rule: string;
  position: number;
  scoped_permissions: string[];
  effective_skills: string[];
  issues: string[];
}

export interface ControlPlaneTeamView {
  id: string;
  key: string;
  name: string;
  description: string;
  goal: string;
  orchestration_mode: string;
  status: ControlPlaneStatus;
  permissions: string[];
  guardrails: ControlPlaneGuardrails;
  members: ControlPlaneTeamMemberView[];
  effective_permissions: string[];
  issues: string[];
  created_by: string | null;
  updated_by: string | null;
  created_at: string;
  updated_at: string;
}

export interface ControlPlaneTeamInput {
  key?: string;
  name?: string;
  description?: string;
  goal?: string;
  orchestration_mode?: string;
  permissions?: string[];
  guardrails?: ControlPlaneGuardrailsInput;
  members?: ControlPlaneTeamMemberInput[];
  workflow_id?: string;
  add_to_workflow?: boolean;
  block_stage?: string;
  block_label?: string;
  change_note?: string;
}

export interface ControlPlaneWorkflowBlock {
  id: string;
  type: "stage" | "agent" | "team" | "gate" | string;
  label: string;
  stage?: string;
  agent_id?: string;
  team_id?: string;
  approval_gate: boolean;
  on_failure: string;
  note?: string;
  /** Optional canvas coordinates for the visual sequence composer. */
  x?: number;
  y?: number;
}

export interface WorkflowSignal {
  key: string;
  label: string;
  category: string;
  description: string;
  enabled: boolean;
  tracked: string[];
}

export interface WorkflowSignalsConfig {
  daily_quota: number;
  signals: WorkflowSignal[];
}

export interface ControlPlaneWorkflowVersion {
  version: number;
  name: string;
  description: string;
  status: string;
  change_note: string;
  created_by: string | null;
  created_by_email: string;
  created_at: string;
}

export interface ControlPlaneWorkflowIssue {
  block_id?: string;
  severity: "error" | "warning";
  message: string;
}

export interface ControlPlaneWorkflowView {
  id: string;
  key: string;
  name: string;
  description: string;
  status: "draft" | "published" | "archived";
  builtin: boolean;
  version: number;
  published_version: number | null;
  blocks: ControlPlaneWorkflowBlock[];
  signals_config: WorkflowSignalsConfig;
  versions: ControlPlaneWorkflowVersion[];
  issues: ControlPlaneWorkflowIssue[];
  block_count: number;
  created_at: string;
  updated_at: string;
}

export interface ControlPlaneBlockInput {
  id?: string;
  type: string;
  stage?: string;
  agent_id?: string;
  team_id?: string;
  label?: string;
  approval_gate?: boolean;
  on_failure?: string;
  note?: string;
  x?: number;
  y?: number;
  position?: number;
  change_note?: string;
}

export interface ControlPlaneWorkflowInput {
  key?: string;
  name?: string;
  description?: string;
  start_canonical?: boolean;
  blocks?: ControlPlaneBlockInput[];
  change_note?: string;
}

export interface ControlPlaneOperator {
  user_id: string;
  email: string;
  org_id: string;
  org_name: string;
  org_slug: string;
  is_super_admin: boolean;
  can_mutate: boolean;
  console_permissions: string[];
  grantable_ai_permissions: string[];
}

export interface ControlPlaneTotals {
  agents: number;
  agents_active: number;
  agents_draft: number;
  agents_paused: number;
  agents_archived: number;
  skills: number;
  custom_skills: number;
  disabled_skills: number;
  teams: number;
  teams_active: number;
  workflows: number;
  workflows_published: number;
  workflows_draft: number;
  sensitive_grants: number;
  external_grants: number;
  auto_execution_agents: number;
  waived_approval_agents: number;
  waived_approval_teams?: number;
}

export interface ControlPlaneOverview {
  generated_at: string;
  policy_version: string;
  binding_note: string;
  runtime: RuntimeIdentity;
  operator: ControlPlaneOperator;
  catalog: {
    stages: ControlPlaneStage[];
    ai_permissions: ControlPlaneAIPermission[];
    autonomy_levels: ControlPlaneAutonomyLevel[];
    orchestration_modes: ControlPlaneOrchestrationMode[];
    block_types: ControlPlaneBlockType[];
    on_failure_modes: string[];
    channels: string[];
    action_types: string[];
    tool_names: string[];
    console_tabs: ControlPlaneConsoleTab[];
    limits: {
      max_workflow_blocks: number;
      max_team_members: number;
      max_actions_per_day: number;
      max_instructions_len: number;
    };
  };
  agents: ControlPlaneAgentView[];
  skills: ControlPlaneSkillView[];
  teams: ControlPlaneTeamView[];
  workflows: ControlPlaneWorkflowView[];
  connected_tools: ConnectedTools;
  security: { rules: string[]; totals: ControlPlaneTotals };
}

export interface ControlPlaneAuthCheck { name: string; passed: boolean; detail: string; }

export interface ControlPlaneAuthorizationDecision {
  allowed: boolean;
  decision: "allow" | "deny";
  reasons: string[];
  checks: ControlPlaneAuthCheck[];
  agent_id: string | null;
  agent_name: string;
  team_id: string | null;
  team_name: string;
  effective_permissions: string[];
  effective_skills: string[];
  approval_required: boolean;
  autonomy: string;
  guardrails?: ControlPlaneGuardrails;
  policy_version: string;
  note: string;
}

export interface ControlPlaneAuthorizationInput {
  agent_id?: string;
  team_id?: string;
  skill_key?: string;
  permission?: string;
  stage?: string;
  channel?: string;
  action_type?: string;
}

// ── Runtime runs, telemetry, traces, audit, memory ──────────────────────────

export interface RunAgentInput {
  agent_id: string;
  team_id?: string;
  connection_id?: string;
  model?: string;
  prompt: string;
  session_id?: string;
  max_iterations?: number;
}

export interface RunToolCall {
  name: string;
  arguments: string;
  result_preview: string;
  ok: boolean;
  duration_ms: number;
}

export interface RunAgentResult {
  trace_id: string;
  status: string;
  agent_id: string;
  agent_key: string;
  agent_name: string;
  team_id?: string;
  team_name?: string;
  connection_id?: string;
  connection_name?: string;
  session_id: string;
  response: string;
  model: string;
  provider: string;
  autonomy: string;
  approval_required: boolean;
  effective_permissions: string[];
  effective_skills: string[];
  iterations: number;
  tool_calls: RunToolCall[];
  tokens_in: number;
  tokens_out: number;
  cost_usd: number;
  duration_ms: number;
}

export interface OperationsTraceHealth {
  total: number;
  succeeded: number;
  failed: number;
  running: number;
  avg_duration_ms: number;
  total_tokens: number;
  total_cost_usd: number;
}

export interface OperationsKindStat { kind: string; total: number; failed: number; running: number; avg_duration_ms: number; }
export interface OperationsStageStat { stage: string; spans: number; failed: number; avg_duration_ms: number; }
export interface OperationsModelStat {
  provider: string; model: string; calls: number; failed: number;
  tokens_in: number; tokens_out: number; cost_usd: number; avg_duration_ms: number;
}
export interface OperationsToolStat { tool_name: string; calls: number; failed: number; avg_duration_ms: number; }
export interface OperationsSessions { sessions: number; turns: number; tokens: number; last_turn_at: string | null; }

export interface OperationsTurn {
  id: string; agent_id: string; agent_name: string; session_id: string;
  role: string; content_preview: string; token_count: number; created_at: string;
}

export interface AgentOperationsSummary {
  generated_at: string;
  hours: number;
  agent_id?: string;
  service: { name: string; version: string; uptime_seconds: number };
  runtime: RuntimeIdentity;
  traces: OperationsTraceHealth;
  kinds: OperationsKindStat[];
  stages: OperationsStageStat[];
  models: OperationsModelStat[];
  tools: OperationsToolStat[];
  sessions: OperationsSessions;
  recent_turns: OperationsTurn[];
  audit_24h?: number;
  cost_note: string;
}

export interface AgentTraceRun {
  trace_id: string;
  kind: string;
  status: string;
  agent_id: string;
  agent_name: string;
  team_id: string;
  team_name: string;
  model: string;
  prompt_version: string;
  started_at: string;
  finished_at: string | null;
  duration_ms: number;
  total_tokens: number;
  total_cost_usd: number;
  error: string;
}

export interface AgentTraceDetail extends AgentTraceRun {
  input: unknown;
  output: unknown;
}

export interface AgentTraceSpan {
  id: string;
  stage: string;
  name: string;
  status: string;
  started_at: string;
  duration_ms: number;
  model: string;
  prompt_version: string;
  tool_name: string;
  tool_args: unknown;
  input: unknown;
  output: unknown;
  tokens_in: number;
  tokens_out: number;
  cost_usd: number;
  error: string;
}

export interface AuditEntry {
  id: string;
  actor_user_id: string | null;
  actor_email: string;
  action: string;
  target_type: string;
  target_id: string;
  before: unknown;
  after: unknown;
  reason: string;
  created_at: string;
}

export interface MemoryFact {
  id: string;
  agent_id: string;
  key: string;
  content: string;
  created_at: string;
  updated_at: string;
}

export interface Job {
  id: string;
  kind: string;
  status: "queued" | "running" | "succeeded" | "failed" | "dead" | string;
  payload: unknown;
  result: unknown;
  error: string;
  attempts: number;
  max_attempts: number;
  run_at: string;
  started_at: string | null;
  finished_at: string | null;
  created_at: string;
  updated_at: string;
}

export interface JobCounts {
  queued: number;
  running: number;
  succeeded: number;
  failed: number;
  dead: number;
}

export interface EventRecord {
  id: string;
  topic: string;
  status: "pending" | "processing" | "processed" | "failed" | "dead" | string;
  payload: unknown;
  attempts: number;
  max_attempts: number;
  error: string;
  available_at: string;
  processed_at: string | null;
  created_at: string;
  updated_at: string;
}

export interface EventCounts {
  pending: number;
  processing: number;
  processed: number;
  failed: number;
  dead: number;
}

export interface RuntimeConfig {
  service: { name: string; version: string; app_env: string; uptime_seconds: number };
  policy_version: string;
  runtime: RuntimeIdentity;
  model_fallback: {
    kind: string;
    base_url: string;
    model: string;
    has_api_key: boolean;
    configured: boolean;
    timeout_seconds: number;
    max_agent_iterations: number;
  };
  secret_encryption: { algorithm: string; key_source: "dedicated" | "jwt-secret-fallback" | "local-generated" | string };
  worker: { enabled: boolean; interval_seconds: number; provider_probe_interval_seconds: number };
  limits: Record<string, number>;
  catalogs: Record<string, number>;
}

function queryString(params: Record<string, string | number | undefined>): string {
  const q = new URLSearchParams();
  for (const [key, value] of Object.entries(params)) {
    if (value !== undefined && value !== "") q.set(key, String(value));
  }
  const encoded = q.toString();
  return encoded ? `?${encoded}` : "";
}

export const adminAPI = {
  // Auth
  login: (email: string, password: string, orgId?: string) =>
    api.post<LoginResponse>("/auth/login", orgId ? { email, password, org_id: orgId } : { email, password }),
  signup: (data: SignupInput) => api.post<LoginResponse>("/auth/signup", data),
  me: () => api.get<{ user: User; org: OrgInfo; orgs: OrgMembership[] }>("/auth/me"),
  logout: () => api.post<{ ok: boolean }>("/auth/logout"),
  switchOrg: (orgId: string) => api.post<LoginResponse>("/auth/switch-org", { org_id: orgId }),
  listOrgs: () => api.get<{ orgs: OrgMembership[]; current_id: string }>("/orgs"),
  createOrg: (name: string) => api.post<LoginResponse>("/orgs", { name }),
  updateOrg: (id: string, name: string) => api.patch<{ org: OrgInfo }>(`/orgs/${id}`, { name }),

  // Control plane
  getAgentControlPlane: () =>
    api.get<ControlPlaneOverview>("/admin/agent/control-plane"),
  createControlPlaneAgent: (data: ControlPlaneAgentInput) =>
    api.post<{ agent: ControlPlaneAgentView; workflow: ControlPlaneWorkflowView | null }>("/admin/agent/control-plane/agents", data),
  updateControlPlaneAgent: (id: string, data: ControlPlaneAgentInput) =>
    api.patch<{ agent: ControlPlaneAgentView }>(`/admin/agent/control-plane/agents/${id}`, data),
  setControlPlaneAgentStatus: (id: string, status: ControlPlaneStatus, reason = "") =>
    api.post<{ agent: ControlPlaneAgentView; unchanged?: boolean }>(`/admin/agent/control-plane/agents/${id}/status`, { status, reason }),
  createControlPlaneSkill: (data: ControlPlaneSkillInput) =>
    api.post<{ skill: ControlPlaneSkillView }>("/admin/agent/control-plane/skills", data),
  updateControlPlaneSkill: (id: string, data: ControlPlaneSkillInput) =>
    api.patch<{ skill: ControlPlaneSkillView }>(`/admin/agent/control-plane/skills/${id}`, data),
  createControlPlaneTeam: (data: ControlPlaneTeamInput) =>
    api.post<{ team: ControlPlaneTeamView; workflow: ControlPlaneWorkflowView | null; block?: ControlPlaneWorkflowBlock }>("/admin/agent/control-plane/teams", data),
  updateControlPlaneTeam: (id: string, data: ControlPlaneTeamInput) =>
    api.patch<{ team: ControlPlaneTeamView }>(`/admin/agent/control-plane/teams/${id}`, data),
  setControlPlaneTeamStatus: (id: string, status: ControlPlaneStatus, reason = "") =>
    api.post<{ team: ControlPlaneTeamView; unchanged?: boolean }>(`/admin/agent/control-plane/teams/${id}/status`, { status, reason }),
  createControlPlaneWorkflow: (data: ControlPlaneWorkflowInput) =>
    api.post<{ workflow: ControlPlaneWorkflowView }>("/admin/agent/control-plane/workflows", data),
  updateControlPlaneWorkflow: (id: string, data: ControlPlaneWorkflowInput) =>
    api.patch<{ workflow: ControlPlaneWorkflowView }>(`/admin/agent/control-plane/workflows/${id}`, data),
  addControlPlaneWorkflowBlock: (id: string, data: ControlPlaneBlockInput) =>
    api.post<{ workflow: ControlPlaneWorkflowView; block: ControlPlaneWorkflowBlock }>(`/admin/agent/control-plane/workflows/${id}/blocks`, data),
  publishControlPlaneWorkflow: (id: string) =>
    api.post<{ workflow: ControlPlaneWorkflowView; unchanged?: boolean }>(`/admin/agent/control-plane/workflows/${id}/publish`),
  updateWorkflowSignals: (id: string, signalsConfig: WorkflowSignalsConfig) =>
    api.patch<{ workflow: ControlPlaneWorkflowView }>(`/admin/agent/control-plane/workflows/${id}/signals`, { signals_config: signalsConfig }),
  getWorkflowSignalTelemetry: (id: string) =>
    api.get<{ telemetry: Record<string, number> }>(`/admin/agent/control-plane/workflows/${id}/signals/telemetry`),
  authorizeControlPlane: (data: ControlPlaneAuthorizationInput) =>
    api.post<ControlPlaneAuthorizationDecision>("/admin/agent/control-plane/authorize", data),

  // Model providers
  listProviders: () => api.get<ProvidersResponse>("/admin/agent/providers"),
  createProvider: (data: ProviderConnectionInput) =>
    api.post<{ provider: ProviderConnection }>("/admin/agent/providers", data),
  updateProvider: (id: string, data: ProviderConnectionInput) =>
    api.patch<{ provider: ProviderConnection }>(`/admin/agent/providers/${id}`, data),
  deleteProvider: (id: string) =>
    api.delete<{ ok: boolean }>(`/admin/agent/providers/${id}`),
  discoverProviderModels: (data: DiscoverModelsInput) =>
    api.post<{ models: string[] }>("/admin/agent/providers/discover", data),
  discoverLocalProviders: () =>
    api.get<{ candidates: LocalProviderCandidate[] }>("/admin/agent/providers/local"),
  exchangeOpenRouterCode: (data: OpenRouterExchangeInput) =>
    api.post<{ provider: ProviderConnection }>("/admin/agent/providers/oauth/openrouter", data),

  // Messaging channels (SMS / iMessage via Photon)
  listChannels: () => api.get<{ channels: ChannelConnection[] }>("/admin/agent/channels"),
  createChannel: (data: ChannelInput) => api.post<{ channel: ChannelConnection }>("/admin/agent/channels", data),
  updateChannel: (id: string, data: ChannelInput) => api.patch<{ channel: ChannelConnection }>(`/admin/agent/channels/${id}`, data),
  deleteChannel: (id: string) => api.delete<{ ok: boolean }>(`/admin/agent/channels/${id}`),

  // Contacts, conversations (inbox) and message approvals
  listContacts: (q = "", limit = 200) => api.get<{ contacts: Contact[] }>(`/admin/agent/contacts${queryString({ q, limit })}`),
  createContact: (data: ContactInput) => api.post<{ contact: Contact }>("/admin/agent/contacts", data),
  updateContact: (id: string, data: ContactInput) => api.patch<{ contact: Contact }>(`/admin/agent/contacts/${id}`, data),
  deleteContact: (id: string) => api.delete<{ ok: boolean }>(`/admin/agent/contacts/${id}`),
  listConversations: (limit = 100) => api.get<{ conversations: Conversation[] }>(`/admin/agent/conversations${queryString({ limit })}`),
  getConversation: (id: string, limit = 200) =>
    api.get<{ conversation: Conversation; messages: Message[] }>(`/admin/agent/conversations/${id}${queryString({ limit })}`),
  updateConversation: (id: string, data: { status?: string; automation_paused?: boolean }) =>
    api.patch<{ conversation: Conversation }>(`/admin/agent/conversations/${id}`, data),
  sendConversationMessage: (id: string, body: string) =>
    api.post<{ message: Message }>(`/admin/agent/conversations/${id}/messages`, { body }),
  listApprovals: (status = "", limit = 100) => api.get<{ approvals: MessageApproval[] }>(`/admin/agent/approvals${queryString({ status, limit })}`),
  approveMessage: (id: string, body?: string) => api.post<{ approval: MessageApproval; job: Job | null }>(`/admin/agent/approvals/${id}/approve`, body ? { body } : {}),
  rejectMessage: (id: string, reason = "") => api.post<{ approval: MessageApproval }>(`/admin/agent/approvals/${id}/reject`, { reason }),

  // Playbooks (executable messaging sequences) and starter templates
  listPlaybookTemplates: () => api.get<{ templates: PlaybookTemplate[]; setup: PlaybookSetupStatus }>("/admin/agent/playbook-templates"),
  installPlaybookTemplates: (keys: string[] = []) =>
    api.post<{ installed: Playbook[]; playbooks: Playbook[] }>("/admin/agent/playbook-templates/install", { keys }),
  listPlaybooks: () => api.get<{ playbooks: Playbook[] }>("/admin/agent/playbooks"),
  createPlaybook: (data: PlaybookInput) => api.post<{ playbook: Playbook }>("/admin/agent/playbooks", data),
  updatePlaybook: (id: string, data: PlaybookInput) => api.patch<{ playbook: Playbook }>(`/admin/agent/playbooks/${id}`, data),
  deletePlaybook: (id: string) => api.delete<{ ok: boolean }>(`/admin/agent/playbooks/${id}`),
  runPlaybook: (id: string, contactId: string) => api.post<{ run: PlaybookRun }>(`/admin/agent/playbooks/${id}/run`, { contact_id: contactId }),
  listPlaybookRuns: (playbookId = "", limit = 50) =>
    api.get<{ runs: PlaybookRun[] }>(`/admin/agent/playbooks/runs${queryString({ playbook_id: playbookId, limit })}`),

  // Connected runtime tools (custom HTTP tools + remote MCP servers)
  createCustomTool: (data: CustomToolInput) => api.post<{ tool: CustomTool }>("/admin/agent/tools", data),
  updateCustomTool: (id: string, data: CustomToolInput) => api.patch<{ tool: CustomTool }>(`/admin/agent/tools/${id}`, data),
  deleteCustomTool: (id: string) => api.delete<{ ok: boolean }>(`/admin/agent/tools/${id}`),
  testCustomTool: (id: string, args: Record<string, unknown>) =>
    api.post<CustomToolTestResult>(`/admin/agent/tools/${id}/test`, { args }),
  createMCPServer: (data: MCPServerInput) => api.post<{ server: MCPServer }>("/admin/agent/tools/mcp", data),
  updateMCPServer: (id: string, data: MCPServerInput) => api.patch<{ server: MCPServer }>(`/admin/agent/tools/mcp/${id}`, data),
  refreshMCPServer: (id: string) => api.post<{ server: MCPServer }>(`/admin/agent/tools/mcp/${id}/refresh`, {}),
  deleteMCPServer: (id: string) => api.delete<{ ok: boolean }>(`/admin/agent/tools/mcp/${id}`),

  // Runtime & telemetry
  runAgent: (data: RunAgentInput) =>
    api.post<RunAgentResult>("/admin/agent/run", data),
  getAgentOperations: (hours: number, agentID?: string) =>
    api.get<AgentOperationsSummary>(`/admin/agent/operations${queryString({ hours, agent_id: agentID })}`),
  listAgentTraces: (params?: { limit?: number; status?: string; kind?: string; agent_id?: string }) =>
    api.get<{ traces: AgentTraceRun[] }>(`/admin/agent/traces${queryString({
      limit: params?.limit, status: params?.status, kind: params?.kind, agent_id: params?.agent_id,
    })}`),
  getAgentTrace: (traceId: string) =>
    api.get<{ trace: AgentTraceDetail; spans: AgentTraceSpan[] }>(`/admin/agent/traces/${encodeURIComponent(traceId)}`),
  listAudit: (limit = 50) =>
    api.get<{ entries: AuditEntry[] }>(`/admin/agent/audit${queryString({ limit })}`),
  listMemories: (agentID: string, q = "", limit = 50) =>
    api.get<{ facts: MemoryFact[] }>(`/admin/agent/memories${queryString({ agent_id: agentID, q, limit })}`),
  listTurns: (params?: { agent_id?: string; limit?: number }) =>
    api.get<{ turns: OperationsTurn[] }>(`/admin/agent/turns${queryString({ agent_id: params?.agent_id, limit: params?.limit })}`),

  // Jobs, events & configuration
  listJobs: (params?: { limit?: number; status?: string; kind?: string }) =>
    api.get<{ jobs: Job[]; counts: JobCounts }>(`/admin/agent/jobs${queryString({
      limit: params?.limit, status: params?.status, kind: params?.kind,
    })}`),
  retryJob: (id: string) => api.post<{ job: Job }>(`/admin/agent/jobs/${id}/retry`),
  listEvents: (params?: { limit?: number; status?: string; topic?: string }) =>
    api.get<{ events: EventRecord[]; counts: EventCounts }>(`/admin/agent/events${queryString({
      limit: params?.limit, status: params?.status, topic: params?.topic,
    })}`),
  replayEvent: (id: string) => api.post<{ event: EventRecord }>(`/admin/agent/events/${id}/replay`),
  probeProvider: (id: string) => api.post<{ job: Job; deduplicated: boolean }>(`/admin/agent/providers/${id}/probe`),
  getConfig: () => api.get<RuntimeConfig>("/admin/agent/config"),

  // Operators (super admin)
  listOperators: () => api.get<{ operators: User[] }>("/admin/operators"),
  createOperator: (data: OperatorInput) => api.post<{ operator: User }>("/admin/operators", data),
  updateOperator: (id: string, data: OperatorUpdateInput) => api.patch<{ operator: User }>(`/admin/operators/${id}`, data),
  deleteOperator: (id: string) => api.delete<{ ok: boolean }>(`/admin/operators/${id}`),
};
