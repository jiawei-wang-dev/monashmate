/** Loop 阶段与状态的展示映射。 */

export const PHASE_LABEL: Record<string, string> = {
  human_in_loop: "Human review required",
  human_on_loop: "Human oversight",
  human_out_of_loop: "Automated operation",
};

export const PHASE_DESC: Record<string, string> = {
  human_in_loop: "A reviewer approves changes before release.",
  human_on_loop: "Low-confidence changes go to the review queue.",
  human_out_of_loop: "Automation operates within approved limits.",
};

export function phaseLabel(phase?: string): string {
  return PHASE_LABEL[phase || ""] || phase || "Unknown";
}

export function phaseBadgeClass(phase?: string): string {
  if (phase === "human_out_of_loop") return "badgeGreen";
  if (phase === "human_on_loop") return "badgeAmber";
  return "badgeBlue";
}

export const LOOP_STAGES = [
  { key: "execute", name: "Execute", desc: "Answer using the current rules and record a trace" },
  { key: "observe", name: "Observe", desc: "Collect feedback and usage signals" },
  { key: "reflect", name: "Reflect", desc: "Investigate issues in retrieval, intent and answers" },
  { key: "adapt", name: "Adapt", desc: "Prepare changes for review" },
  { key: "deploy", name: "Deploy", desc: "Release approved changes after evaluation" },
];
