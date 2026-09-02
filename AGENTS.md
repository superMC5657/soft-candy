## Agent skills

### Issue tracker

Issues are tracked as local markdown files under `.scratch/<feature>/` in this repo; completed feature directories are moved to `.scratch/archive/`. See `docs/agents/issue-tracker.md`.

### Triage labels

Five canonical roles with label strings equal to their names: `needs-triage`, `needs-info`, `ready-for-agent`, `ready-for-human`, `wontfix`. See `docs/agents/triage-labels.md`.

### Domain docs

Single-context — one `CONTEXT.md` + `docs/adr/` at the repo root. See `docs/agents/domain.md`.

## Notes

- 每次完成更新后需要你将完成的工作同步到需求和过程文档里，确保用户知道哪些工作做了，哪些未完成，完成的话就在需求的标题栏打上✅，如果需求不在需要了，请用删除线标识，让用户清除这些功能不再被需要
- 过程文档分工：版本历史（2.x 追加式记录）写入 `docs/changelog.md`；`docs/project-status.md` 只维护「当前状态」（概览/规划/运行方式/风险），不要往里追加历史小节
- 改动设计令牌（global.css）、默认设备数、管理端路由或文档结构后，跑 `pwsh scripts/check-docs.ps1` 验证文档↔代码一致性