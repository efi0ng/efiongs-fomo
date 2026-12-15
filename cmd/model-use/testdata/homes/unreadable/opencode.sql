pragma journal_mode=wal;
create table session_message (id text, session_id text, type text, seq integer, time_created integer, time_updated integer, data text);
create table session_v2 (id text, project_id text, parent_id text, directory text, time_created integer, time_updated integer);
create table session_part (message_id text, session_id text, ordinal integer, type text, call_id text, time_created integer, time_updated integer, data text);
insert into session_v2 values ('oc', 'prj', null, 'C:\Users\example\worktrees\plan', 1796126400000, 1796126400000);
insert into session_message values ('m1', 'oc', 'assistant', 1, 1, 1, 'not json');
