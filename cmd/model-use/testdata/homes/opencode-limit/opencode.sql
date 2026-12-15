pragma journal_mode=wal;
create table session_message (id text, session_id text, type text, seq integer, time_created integer, time_updated integer, data text);
create table session_v2 (id text, project_id text, parent_id text, directory text, time_created integer, time_updated integer);
create table session_part (message_id text, session_id text, ordinal integer, type text, call_id text, time_created integer, time_updated integer, data text);
insert into session_message values ('m1', 's', 'assistant', 1, 1796976000001, 1796976000001, '{"model": {"id": "gpt-6.2-sol"}, "tokens": {"input": 1000000, "output": 0, "reasoning": 0, "cache": {"read": 0, "write": 0}}, "cost": 0}');
insert into session_message values ('m2', 's', 'idle', 2, 1796976000002, 1796976000002, '{"outcome": "failed", "error": {"type": "x", "status": 429, "message": "subscription_sharing_usage_limit_exceeded"}}');
