import type { components } from "./schema";

export type User = components["schemas"]["User"];
export type ErrorResponse = components["schemas"]["ErrorResponse"];
export type Line = components["schemas"]["Line"];
export type LineList = components["schemas"]["LineList"];
export type CreateLineRequest = components["schemas"]["CreateLineRequest"];
export type UpdateLineRequest = components["schemas"]["UpdateLineRequest"];
export type Station = components["schemas"]["Station"];
export type StationList = components["schemas"]["StationList"];
export type WorkerRef = components["schemas"]["WorkerRef"];
export type Agent = components["schemas"]["Agent"];
export type AgentList = components["schemas"]["AgentList"];
export type CreateAgentRequest = components["schemas"]["CreateAgentRequest"];
export type UpdateAgentRequest = components["schemas"]["UpdateAgentRequest"];
export type Project = components["schemas"]["Project"];
export type ProjectList = components["schemas"]["ProjectList"];
export type CreateProjectRequest =
  components["schemas"]["CreateProjectRequest"];
export type UpdateProjectRequest =
  components["schemas"]["UpdateProjectRequest"];
export type ProjectRules = components["schemas"]["ProjectRules"];
export type PutProjectRulesRequest =
  components["schemas"]["PutProjectRulesRequest"];
export type ProjectRulesRevision =
  components["schemas"]["ProjectRulesRevision"];
export type ProjectRulesRevisionList =
  components["schemas"]["ProjectRulesRevisionList"];
export type StationConfig = components["schemas"]["StationConfig"];
export type StationConfigUpdate = components["schemas"]["StationConfigUpdate"];
export type ConfigRevision = components["schemas"]["ConfigRevision"];
export type ConfigRevisionList = components["schemas"]["ConfigRevisionList"];
export type Item = components["schemas"]["Item"];
export type ItemList = components["schemas"]["ItemList"];
export type LineSummary = components["schemas"]["LineSummary"];
export type LineStationSummary = components["schemas"]["LineStationSummary"];
export type LineWorker = components["schemas"]["LineWorker"];
export type LineCounts = components["schemas"]["LineCounts"];
export type SendBackCount = components["schemas"]["SendBackCount"];
export type SendBackList = components["schemas"]["SendBackList"];
export type SendBackEntry = components["schemas"]["SendBackEntry"];
export type ItemSendBack = components["schemas"]["ItemSendBack"];
export type ItemSendBackList = components["schemas"]["ItemSendBackList"];
export type CreateItemRequest = components["schemas"]["CreateItemRequest"];
export type ItemRevision = components["schemas"]["ItemRevision"];
export type Artifact = components["schemas"]["Artifact"];
export type ArtifactSummary = components["schemas"]["ArtifactSummary"];
export type ArtifactSummaryList = components["schemas"]["ArtifactSummaryList"];
export type SubmitArtifactRequest =
  components["schemas"]["SubmitArtifactRequest"];
export type ArtifactType = components["schemas"]["ArtifactType"];
export type ArtifactTypeList = components["schemas"]["ArtifactTypeList"];
export type ArtifactVersion = components["schemas"]["ArtifactVersion"];
export type CreateArtifact = components["schemas"]["CreateArtifact"];
export type Message = components["schemas"]["Message"];
export type MessageList = components["schemas"]["MessageList"];
export type CreateMessageRequest =
  components["schemas"]["CreateMessageRequest"];
export type ApiKey = components["schemas"]["ApiKey"];
export type CreatedApiKey = components["schemas"]["CreatedApiKey"];
export type McpSession = components["schemas"]["McpSession"];
export type McpSessionList = components["schemas"]["McpSessionList"];
export type ReviewRequest = components["schemas"]["ReviewRequest"];
export type ItemDecision = components["schemas"]["ItemDecision"];
export type ItemDecisionList = components["schemas"]["ItemDecisionList"];
export type ItemFlag = components["schemas"]["ItemFlag"];
export type ItemLinkType = components["schemas"]["ItemLinkType"];
