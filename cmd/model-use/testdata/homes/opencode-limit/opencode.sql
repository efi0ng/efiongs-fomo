pragma journal_mode=wal;
create table session_message (id text, session_id text, type text, seq integer, time_created integer, time_updated integer, data text);
create table session_v2 (id text, project_id text, parent_id text, fork_session_id text, directory text, model text, cost real, tokens_input integer, tokens_output integer, tokens_reasoning integer, tokens_cache_read integer, tokens_cache_write integer, time_created integer, time_updated integer);
insert into session_v2 (id, project_id, parent_id, fork_session_id, directory, model, cost, tokens_input, tokens_output, tokens_reasoning, tokens_cache_read, tokens_cache_write, time_created, time_updated) values ('s', 'prj', null, null, 'dir', '{"id": "gpt-6.2-sol"}', 0, 1000000, 0, 0, 0, 0, 1796976000001, 1796976000002);
create table session_part (message_id text, session_id text, ordinal integer, type text, call_id text, time_created integer, time_updated integer, data text);
insert into session_message values ('m1', 's', 'assistant', 1, 1796976000001, 1796976000001, '{"model": {"id": "gpt-6.2-sol"}, "tokens": {"input": 1000000, "output": 0, "reasoning": 0, "cache": {"read": 0, "write": 0}}, "cost": 0}');
insert into session_message values ('m2', 's', 'idle', 2, 1796976000002, 1796976000002, '{"outcome": "failed", "error": {"type": "x", "status": 429, "message": "subscription_sharing_usage_limit_exceeded"}}');
