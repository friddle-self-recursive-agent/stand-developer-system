# interfaces/

developer-pipeline 契约（v1）由 ops 实现接入：本系统 provides `{interface: developer-pipeline, version: v1, impl: ops}`，
ops 集 = repo-pull / code-edit / code-commit / build-status / system-compose（⊇ 契约 op 集，interface.md 规则 3）。
契约权威归 core_system（interfaces 契约面），本仓只落 impl 侧 connector 与 provider 台账。
