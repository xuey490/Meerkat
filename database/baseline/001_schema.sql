-- ============================================================
-- Meerkat 数据库基线（schema）——由 pg_dump 从基线库导出于 2026-12-17
-- 新装环境由 database/migrate 脚本一次性导入；此后结构变更一律走
-- database/migrations/NNN_xxx.sql 增量迁移，禁止修改本文件。
-- ============================================================
--
-- PostgreSQL database dump
--

\restrict RAHF0ki8bgSJzbMb3itXHOTEVif4w8gWZHUlpcHQr9YanikkTsRLo4WBRbFZUaD

-- Dumped from database version 18.4
-- Dumped by pg_dump version 18.4

SET statement_timeout = 0;
SET lock_timeout = 0;
SET idle_in_transaction_session_timeout = 0;
SET transaction_timeout = 0;
SET client_encoding = 'UTF8';
SET standard_conforming_strings = on;
SELECT pg_catalog.set_config('search_path', '', false);
SET check_function_bodies = false;
SET xmloption = content;
SET client_min_messages = warning;
SET row_security = off;

--
-- Name: public; Type: SCHEMA; Schema: -; Owner: -
--

-- *not* creating schema, since initdb creates it


--
-- Name: SCHEMA public; Type: COMMENT; Schema: -; Owner: -
--

COMMENT ON SCHEMA public IS '';


SET default_tablespace = '';

SET default_table_access_method = heap;

--
-- Name: agent_ip_histories; Type: TABLE; Schema: public; Owner: -
--

CREATE TABLE public.agent_ip_histories (
    id bigint NOT NULL,
    agent_id character varying(128),
    ip_address character varying(64),
    first_seen timestamp with time zone,
    last_seen timestamp with time zone
);


--
-- Name: agent_ip_histories_id_seq; Type: SEQUENCE; Schema: public; Owner: -
--

CREATE SEQUENCE public.agent_ip_histories_id_seq
    START WITH 1
    INCREMENT BY 1
    NO MINVALUE
    NO MAXVALUE
    CACHE 1;


--
-- Name: agent_ip_histories_id_seq; Type: SEQUENCE OWNED BY; Schema: public; Owner: -
--

ALTER SEQUENCE public.agent_ip_histories_id_seq OWNED BY public.agent_ip_histories.id;


--
-- Name: agents; Type: TABLE; Schema: public; Owner: -
--

CREATE TABLE public.agents (
    id character varying(128) NOT NULL,
    hostname character varying(255),
    last_heartbeat_at timestamp with time zone,
    last_metric_at timestamp with time zone,
    last_sequence bigint,
    created_at timestamp with time zone,
    updated_at timestamp with time zone,
    current_ip character varying(64),
    os character varying(64),
    architecture character varying(32),
    environment character varying(64),
    site character varying(64),
    role character varying(64),
    labels_json jsonb,
    agent_version character varying(64),
    telegraf_version character varying(64),
    config_version character varying(128),
    boot_id character varying(128),
    online_state character varying(16),
    telegraf_state character varying(16),
    last_telegraf_metric timestamp with time zone,
    queue_bytes bigint,
    dropped_batches bigint,
    telegraf_running boolean,
    telegraf_pid bigint,
    agent_started_at timestamp with time zone,
    agent_memory_bytes bigint,
    agent_goroutines bigint,
    queue_capacity_bytes bigint,
    queue_usage_percent numeric,
    queue_alert_level text,
    os_version text,
    system_time timestamp with time zone,
    memory_total_bytes bigint,
    memory_used_bytes bigint,
    process_count bigint,
    listening_port_count bigint,
    load1 numeric,
    system_uptime_seconds bigint,
    cpu_model character varying(255),
    physical_cpu_cores bigint,
    logical_cpu_cores bigint,
    hardware_temperature_c numeric,
    processes_json jsonb,
    temperatures_json jsonb,
    event_metrics_json jsonb,
    change_sources_json jsonb,
    perception_capabilities_json jsonb
);


--
-- Name: alert_channels; Type: TABLE; Schema: public; Owner: -
--

CREATE TABLE public.alert_channels (
    id bigint NOT NULL,
    name character varying(128) NOT NULL,
    type character varying(16) NOT NULL,
    config_json jsonb DEFAULT '{}'::jsonb NOT NULL,
    enabled boolean DEFAULT true NOT NULL,
    created_at timestamp with time zone,
    updated_at timestamp with time zone
);


--
-- Name: alert_channels_id_seq; Type: SEQUENCE; Schema: public; Owner: -
--

CREATE SEQUENCE public.alert_channels_id_seq
    START WITH 1
    INCREMENT BY 1
    NO MINVALUE
    NO MAXVALUE
    CACHE 1;


--
-- Name: alert_channels_id_seq; Type: SEQUENCE OWNED BY; Schema: public; Owner: -
--

ALTER SEQUENCE public.alert_channels_id_seq OWNED BY public.alert_channels.id;


--
-- Name: alert_events; Type: TABLE; Schema: public; Owner: -
--

CREATE TABLE public.alert_events (
    id bigint NOT NULL,
    alert_id bigint,
    agent_id character varying(128),
    metric_key character varying(64),
    event character varying(32),
    from_state character varying(16),
    to_state character varying(16),
    value numeric,
    message text,
    created_at timestamp with time zone
);


--
-- Name: alert_events_id_seq; Type: SEQUENCE; Schema: public; Owner: -
--

CREATE SEQUENCE public.alert_events_id_seq
    START WITH 1
    INCREMENT BY 1
    NO MINVALUE
    NO MAXVALUE
    CACHE 1;


--
-- Name: alert_events_id_seq; Type: SEQUENCE OWNED BY; Schema: public; Owner: -
--

ALTER SEQUENCE public.alert_events_id_seq OWNED BY public.alert_events.id;


--
-- Name: alert_notifications; Type: TABLE; Schema: public; Owner: -
--

CREATE TABLE public.alert_notifications (
    id bigint NOT NULL,
    alert_id bigint,
    rule_id bigint,
    channel_id bigint,
    channel_type character varying(16),
    event character varying(16),
    status character varying(16),
    error_message text,
    created_at timestamp with time zone
);


--
-- Name: alert_notifications_id_seq; Type: SEQUENCE; Schema: public; Owner: -
--

CREATE SEQUENCE public.alert_notifications_id_seq
    START WITH 1
    INCREMENT BY 1
    NO MINVALUE
    NO MAXVALUE
    CACHE 1;


--
-- Name: alert_notifications_id_seq; Type: SEQUENCE OWNED BY; Schema: public; Owner: -
--

ALTER SEQUENCE public.alert_notifications_id_seq OWNED BY public.alert_notifications.id;


--
-- Name: alert_rule_channels; Type: TABLE; Schema: public; Owner: -
--

CREATE TABLE public.alert_rule_channels (
    rule_id bigint NOT NULL,
    channel_id bigint NOT NULL
);


--
-- Name: alert_rules; Type: TABLE; Schema: public; Owner: -
--

CREATE TABLE public.alert_rules (
    id bigint NOT NULL,
    name character varying(255),
    metric character varying(128),
    warning_threshold numeric,
    critical_threshold numeric,
    trigger_cycles bigint,
    recovery_cycles bigint,
    enabled boolean,
    selector_json jsonb,
    created_at timestamp with time zone,
    updated_at timestamp with time zone,
    metric_key character varying(64),
    scope character varying(16),
    target character varying(128),
    for_seconds bigint,
    breach_ratio numeric,
    remind_interval_seconds bigint,
    cooldown_seconds bigint,
    params_json text,
    remind_interval_critical_seconds bigint DEFAULT 0,
    operator character varying(4) DEFAULT '>='::character varying,
    notify_window_seconds bigint DEFAULT 0
);


--
-- Name: alert_rules_id_seq; Type: SEQUENCE; Schema: public; Owner: -
--

CREATE SEQUENCE public.alert_rules_id_seq
    START WITH 1
    INCREMENT BY 1
    NO MINVALUE
    NO MAXVALUE
    CACHE 1;


--
-- Name: alert_rules_id_seq; Type: SEQUENCE OWNED BY; Schema: public; Owner: -
--

ALTER SEQUENCE public.alert_rules_id_seq OWNED BY public.alert_rules.id;


--
-- Name: alerts; Type: TABLE; Schema: public; Owner: -
--

CREATE TABLE public.alerts (
    id bigint NOT NULL,
    rule_id bigint,
    agent_id character varying(128),
    target_id character varying(128),
    dedup_key character varying(384),
    state character varying(16),
    current_value numeric,
    first_fired_at timestamp with time zone,
    recovered_at timestamp with time zone,
    acknowledged boolean,
    silenced_until timestamp with time zone,
    created_at timestamp with time zone,
    updated_at timestamp with time zone,
    metric_key character varying(64),
    level character varying(16),
    details_json text,
    last_seen_at timestamp with time zone,
    repeat_count bigint DEFAULT 0,
    last_repeated_at timestamp with time zone,
    closed_at timestamp with time zone,
    close_reason character varying(16),
    rule_name character varying(255) DEFAULT ''::character varying,
    message text DEFAULT ''::text,
    notified_at timestamp with time zone
);


--
-- Name: alerts_id_seq; Type: SEQUENCE; Schema: public; Owner: -
--

CREATE SEQUENCE public.alerts_id_seq
    START WITH 1
    INCREMENT BY 1
    NO MINVALUE
    NO MAXVALUE
    CACHE 1;


--
-- Name: alerts_id_seq; Type: SEQUENCE OWNED BY; Schema: public; Owner: -
--

ALTER SEQUENCE public.alerts_id_seq OWNED BY public.alerts.id;


--
-- Name: audit_records; Type: TABLE; Schema: public; Owner: -
--

CREATE TABLE public.audit_records (
    id bigint NOT NULL,
    actor character varying(128),
    action character varying(128),
    resource character varying(128),
    resource_id character varying(128),
    details_json jsonb,
    created_at timestamp with time zone
);


--
-- Name: audit_records_id_seq; Type: SEQUENCE; Schema: public; Owner: -
--

CREATE SEQUENCE public.audit_records_id_seq
    START WITH 1
    INCREMENT BY 1
    NO MINVALUE
    NO MAXVALUE
    CACHE 1;


--
-- Name: audit_records_id_seq; Type: SEQUENCE OWNED BY; Schema: public; Owner: -
--

ALTER SEQUENCE public.audit_records_id_seq OWNED BY public.audit_records.id;


--
-- Name: batch_exec_items; Type: TABLE; Schema: public; Owner: -
--

CREATE TABLE public.batch_exec_items (
    id bigint NOT NULL,
    task_id bigint,
    agent_id character varying(128),
    hostname character varying(255),
    os character varying(16),
    channel character varying(16),
    status character varying(16),
    exit_code bigint,
    output text,
    error text,
    duration_ms bigint DEFAULT 0,
    created_at timestamp with time zone
);


--
-- Name: batch_exec_items_id_seq; Type: SEQUENCE; Schema: public; Owner: -
--

CREATE SEQUENCE public.batch_exec_items_id_seq
    START WITH 1
    INCREMENT BY 1
    NO MINVALUE
    NO MAXVALUE
    CACHE 1;


--
-- Name: batch_exec_items_id_seq; Type: SEQUENCE OWNED BY; Schema: public; Owner: -
--

ALTER SEQUENCE public.batch_exec_items_id_seq OWNED BY public.batch_exec_items.id;


--
-- Name: batch_exec_tasks; Type: TABLE; Schema: public; Owner: -
--

CREATE TABLE public.batch_exec_tasks (
    id bigint NOT NULL,
    operator character varying(128),
    os character varying(16),
    script_type character varying(16),
    script text,
    timeout_seconds bigint DEFAULT 60,
    concurrency bigint DEFAULT 1,
    total bigint DEFAULT 0,
    success_count bigint DEFAULT 0,
    failed_count bigint DEFAULT 0,
    status character varying(16),
    started_at timestamp with time zone,
    finished_at timestamp with time zone,
    duration_ms bigint DEFAULT 0
);


--
-- Name: batch_exec_tasks_id_seq; Type: SEQUENCE; Schema: public; Owner: -
--

CREATE SEQUENCE public.batch_exec_tasks_id_seq
    START WITH 1
    INCREMENT BY 1
    NO MINVALUE
    NO MAXVALUE
    CACHE 1;


--
-- Name: batch_exec_tasks_id_seq; Type: SEQUENCE OWNED BY; Schema: public; Owner: -
--

ALTER SEQUENCE public.batch_exec_tasks_id_seq OWNED BY public.batch_exec_tasks.id;


--
-- Name: batch_upload_items; Type: TABLE; Schema: public; Owner: -
--

CREATE TABLE public.batch_upload_items (
    id bigint NOT NULL,
    task_id bigint,
    agent_id character varying(128),
    hostname character varying(255),
    os character varying(16),
    channel character varying(16),
    file_name character varying(255),
    remote_path character varying(1024),
    size bigint DEFAULT 0,
    status character varying(16),
    error text,
    duration_ms bigint DEFAULT 0,
    created_at timestamp with time zone
);


--
-- Name: batch_upload_items_id_seq; Type: SEQUENCE; Schema: public; Owner: -
--

CREATE SEQUENCE public.batch_upload_items_id_seq
    START WITH 1
    INCREMENT BY 1
    NO MINVALUE
    NO MAXVALUE
    CACHE 1;


--
-- Name: batch_upload_items_id_seq; Type: SEQUENCE OWNED BY; Schema: public; Owner: -
--

ALTER SEQUENCE public.batch_upload_items_id_seq OWNED BY public.batch_upload_items.id;


--
-- Name: batch_upload_tasks; Type: TABLE; Schema: public; Owner: -
--

CREATE TABLE public.batch_upload_tasks (
    id bigint NOT NULL,
    operator character varying(128),
    os character varying(16),
    target_dir character varying(512),
    files_json text,
    file_count bigint DEFAULT 0,
    total_bytes bigint DEFAULT 0,
    concurrency bigint DEFAULT 1,
    total bigint DEFAULT 0,
    success_count bigint DEFAULT 0,
    failed_count bigint DEFAULT 0,
    status character varying(16),
    started_at timestamp with time zone,
    finished_at timestamp with time zone,
    duration_ms bigint DEFAULT 0
);


--
-- Name: batch_upload_tasks_id_seq; Type: SEQUENCE; Schema: public; Owner: -
--

CREATE SEQUENCE public.batch_upload_tasks_id_seq
    START WITH 1
    INCREMENT BY 1
    NO MINVALUE
    NO MAXVALUE
    CACHE 1;


--
-- Name: batch_upload_tasks_id_seq; Type: SEQUENCE OWNED BY; Schema: public; Owner: -
--

ALTER SEQUENCE public.batch_upload_tasks_id_seq OWNED BY public.batch_upload_tasks.id;


--
-- Name: change_chain_meta; Type: TABLE; Schema: public; Owner: -
--

CREATE TABLE public.change_chain_meta (
    agent_id character varying(128) NOT NULL,
    anchor character varying(64),
    anchor_at timestamp with time zone,
    updated_at timestamp with time zone,
    deleted_hashes text
);


--
-- Name: change_diffs; Type: TABLE; Schema: public; Owner: -
--

CREATE TABLE public.change_diffs (
    agent_id character varying(128) NOT NULL,
    change_id character varying(32) NOT NULL,
    body text,
    truncated boolean,
    created_at timestamp with time zone
);


--
-- Name: change_events; Type: TABLE; Schema: public; Owner: -
--

CREATE TABLE public.change_events (
    id character varying(32) NOT NULL,
    agent_id character varying(128) NOT NULL,
    kind character varying(32) NOT NULL,
    source character varying(32),
    object_type character varying(32),
    object_key text NOT NULL,
    object_label character varying(255),
    actor_kind character varying(32),
    actor_user character varying(128),
    actor_ip character varying(64),
    actor_how character varying(64),
    confidence character varying(16),
    message text,
    count bigint DEFAULT 1,
    labels text,
    fields text,
    added bigint,
    removed bigint,
    hash_from character varying(64),
    hash_to character varying(64),
    truncated boolean,
    observed_at timestamp with time zone NOT NULL,
    detected_at timestamp with time zone,
    prev_hash character varying(64),
    chain_hash character varying(64),
    created_at timestamp with time zone
);


--
-- Name: change_ignore; Type: TABLE; Schema: public; Owner: -
--

CREATE TABLE public.change_ignore (
    id bigint NOT NULL,
    agent_id character varying(128),
    pattern text NOT NULL,
    note text,
    created_by character varying(64),
    created_at timestamp with time zone
);


--
-- Name: change_ignore_id_seq; Type: SEQUENCE; Schema: public; Owner: -
--

CREATE SEQUENCE public.change_ignore_id_seq
    START WITH 1
    INCREMENT BY 1
    NO MINVALUE
    NO MAXVALUE
    CACHE 1;


--
-- Name: change_ignore_id_seq; Type: SEQUENCE OWNED BY; Schema: public; Owner: -
--

ALTER SEQUENCE public.change_ignore_id_seq OWNED BY public.change_ignore.id;


--
-- Name: change_offsets; Type: TABLE; Schema: public; Owner: -
--

CREATE TABLE public.change_offsets (
    agent_id character varying(128) NOT NULL,
    source character varying(32) NOT NULL,
    path text NOT NULL,
    "offset" bigint,
    inode bigint,
    updated_at timestamp with time zone
);


--
-- Name: change_reviews; Type: TABLE; Schema: public; Owner: -
--

CREATE TABLE public.change_reviews (
    agent_id character varying(128) NOT NULL,
    change_id character varying(32) NOT NULL,
    verdict character varying(16) NOT NULL,
    score numeric,
    reasons text,
    reviewed_at timestamp with time zone
);


--
-- Name: change_settings; Type: TABLE; Schema: public; Owner: -
--

CREATE TABLE public.change_settings (
    agent_id character varying(128) NOT NULL,
    settings_json text,
    updated_at timestamp with time zone
);


--
-- Name: change_snapshots; Type: TABLE; Schema: public; Owner: -
--

CREATE TABLE public.change_snapshots (
    agent_id character varying(128) NOT NULL,
    change_id character varying(32) NOT NULL,
    object_key text,
    path text,
    size bigint,
    sha256 character varying(64),
    created_at timestamp with time zone
);


--
-- Name: config_documents; Type: TABLE; Schema: public; Owner: -
--

CREATE TABLE public.config_documents (
    id bigint NOT NULL,
    agent_id character varying(128),
    version character varying(128),
    document_json jsonb,
    signature text,
    active boolean,
    created_at timestamp with time zone
);


--
-- Name: config_documents_id_seq; Type: SEQUENCE; Schema: public; Owner: -
--

CREATE SEQUENCE public.config_documents_id_seq
    START WITH 1
    INCREMENT BY 1
    NO MINVALUE
    NO MAXVALUE
    CACHE 1;


--
-- Name: config_documents_id_seq; Type: SEQUENCE OWNED BY; Schema: public; Owner: -
--

ALTER SEQUENCE public.config_documents_id_seq OWNED BY public.config_documents.id;


--
-- Name: dangerous_commands; Type: TABLE; Schema: public; Owner: -
--

CREATE TABLE public.dangerous_commands (
    id bigint NOT NULL,
    name character varying(128) NOT NULL,
    pattern text NOT NULL,
    match_type character varying(16) NOT NULL,
    enabled boolean DEFAULT true,
    description character varying(255),
    created_at timestamp with time zone,
    updated_at timestamp with time zone
);


--
-- Name: dangerous_commands_id_seq; Type: SEQUENCE; Schema: public; Owner: -
--

CREATE SEQUENCE public.dangerous_commands_id_seq
    START WITH 1
    INCREMENT BY 1
    NO MINVALUE
    NO MAXVALUE
    CACHE 1;


--
-- Name: dangerous_commands_id_seq; Type: SEQUENCE OWNED BY; Schema: public; Owner: -
--

ALTER SEQUENCE public.dangerous_commands_id_seq OWNED BY public.dangerous_commands.id;


--
-- Name: docker_container_states; Type: TABLE; Schema: public; Owner: -
--

CREATE TABLE public.docker_container_states (
    id bigint NOT NULL,
    agent_id character varying(128),
    container_id character varying(128),
    name character varying(255),
    image character varying(255),
    state character varying(32),
    last_seen_at timestamp with time zone
);


--
-- Name: docker_container_states_id_seq; Type: SEQUENCE; Schema: public; Owner: -
--

CREATE SEQUENCE public.docker_container_states_id_seq
    START WITH 1
    INCREMENT BY 1
    NO MINVALUE
    NO MAXVALUE
    CACHE 1;


--
-- Name: docker_container_states_id_seq; Type: SEQUENCE OWNED BY; Schema: public; Owner: -
--

ALTER SEQUENCE public.docker_container_states_id_seq OWNED BY public.docker_container_states.id;


--
-- Name: ec_actions; Type: TABLE; Schema: public; Owner: -
--

CREATE TABLE public.ec_actions (
    id bigint NOT NULL,
    incident_id character varying(32),
    agent_id character varying(128),
    session_id character varying(128),
    step_no bigint,
    tool character varying(64),
    args text,
    risk character varying(16),
    verdict character varying(16),
    rule character varying(128),
    result text,
    reversible boolean,
    operator character varying(64),
    duration_ms bigint,
    source character varying(24),
    created_at timestamp with time zone
);


--
-- Name: ec_actions_id_seq; Type: SEQUENCE; Schema: public; Owner: -
--

CREATE SEQUENCE public.ec_actions_id_seq
    START WITH 1
    INCREMENT BY 1
    NO MINVALUE
    NO MAXVALUE
    CACHE 1;


--
-- Name: ec_actions_id_seq; Type: SEQUENCE OWNED BY; Schema: public; Owner: -
--

ALTER SEQUENCE public.ec_actions_id_seq OWNED BY public.ec_actions.id;


--
-- Name: ec_blocks; Type: TABLE; Schema: public; Owner: -
--

CREATE TABLE public.ec_blocks (
    id bigint NOT NULL,
    agent_id character varying(128),
    ip character varying(64),
    reason character varying(256),
    incident_id character varying(32),
    source character varying(16),
    expires_at timestamp with time zone,
    released_at timestamp with time zone,
    created_at timestamp with time zone
);


--
-- Name: ec_blocks_id_seq; Type: SEQUENCE; Schema: public; Owner: -
--

CREATE SEQUENCE public.ec_blocks_id_seq
    START WITH 1
    INCREMENT BY 1
    NO MINVALUE
    NO MAXVALUE
    CACHE 1;


--
-- Name: ec_blocks_id_seq; Type: SEQUENCE OWNED BY; Schema: public; Owner: -
--

ALTER SEQUENCE public.ec_blocks_id_seq OWNED BY public.ec_blocks.id;


--
-- Name: ec_campaigns; Type: TABLE; Schema: public; Owner: -
--

CREATE TABLE public.ec_campaigns (
    id character varying(32) NOT NULL,
    agent_id character varying(128),
    title character varying(192),
    severity character varying(16),
    status character varying(16),
    score numeric,
    stage_count bigint,
    incident_count bigint,
    stages text,
    subjects text,
    narrative text,
    first_seen timestamp with time zone,
    last_seen timestamp with time zone,
    created_at timestamp with time zone,
    updated_at timestamp with time zone
);


--
-- Name: ec_feedbacks; Type: TABLE; Schema: public; Owner: -
--

CREATE TABLE public.ec_feedbacks (
    id bigint NOT NULL,
    signal_id character varying(32),
    fingerprint character varying(128),
    verdict character varying(24),
    note character varying(256),
    by character varying(64),
    created_at timestamp with time zone
);


--
-- Name: ec_feedbacks_id_seq; Type: SEQUENCE; Schema: public; Owner: -
--

CREATE SEQUENCE public.ec_feedbacks_id_seq
    START WITH 1
    INCREMENT BY 1
    NO MINVALUE
    NO MAXVALUE
    CACHE 1;


--
-- Name: ec_feedbacks_id_seq; Type: SEQUENCE OWNED BY; Schema: public; Owner: -
--

ALTER SEQUENCE public.ec_feedbacks_id_seq OWNED BY public.ec_feedbacks.id;


--
-- Name: ec_incidents; Type: TABLE; Schema: public; Owner: -
--

CREATE TABLE public.ec_incidents (
    id character varying(32) NOT NULL,
    agent_id character varying(128),
    agent_name character varying(128),
    title character varying(192),
    family character varying(64),
    subject character varying(256),
    group_key character varying(256),
    members text,
    member_total bigint,
    severity character varying(16),
    status character varying(24),
    count bigint,
    first_seen timestamp with time zone,
    last_seen timestamp with time zone,
    policy_id bigint,
    policy_name character varying(96),
    mode character varying(16),
    session_id character varying(64),
    summary text,
    verify_state character varying(24),
    campaign_id character varying(32),
    shadow_verdict character varying(24),
    approval_id character varying(128),
    ignored_by character varying(64),
    ignore_note character varying(256),
    created_at timestamp with time zone,
    updated_at timestamp with time zone,
    closed_at timestamp with time zone
);


--
-- Name: ec_policies; Type: TABLE; Schema: public; Owner: -
--

CREATE TABLE public.ec_policies (
    id bigint NOT NULL,
    name character varying(96),
    enabled boolean,
    family character varying(64),
    min_severity character varying(16),
    mode character varying(16),
    cooldown_sec bigint,
    max_writes bigint,
    max_steps bigint,
    max_seconds bigint,
    allow_tools text,
    deny_tools text,
    auto_tools text,
    verify text,
    no_auto_rollback boolean,
    notify character varying(128),
    prompt text,
    description character varying(256),
    consecutive_failures bigint,
    disabled_reason character varying(256),
    last_run_at timestamp with time zone,
    created_at timestamp with time zone,
    updated_at timestamp with time zone
);


--
-- Name: ec_policies_id_seq; Type: SEQUENCE; Schema: public; Owner: -
--

CREATE SEQUENCE public.ec_policies_id_seq
    START WITH 1
    INCREMENT BY 1
    NO MINVALUE
    NO MAXVALUE
    CACHE 1;


--
-- Name: ec_policies_id_seq; Type: SEQUENCE OWNED BY; Schema: public; Owner: -
--

ALTER SEQUENCE public.ec_policies_id_seq OWNED BY public.ec_policies.id;


--
-- Name: ec_quarantines; Type: TABLE; Schema: public; Owner: -
--

CREATE TABLE public.ec_quarantines (
    id bigint NOT NULL,
    incident_id character varying(32),
    agent_id character varying(128),
    original_path character varying(512),
    stored_path character varying(512),
    sha256 character varying(64),
    size bigint,
    mode bigint,
    reason character varying(256),
    restored_at timestamp with time zone,
    created_at timestamp with time zone
);


--
-- Name: ec_quarantines_id_seq; Type: SEQUENCE; Schema: public; Owner: -
--

CREATE SEQUENCE public.ec_quarantines_id_seq
    START WITH 1
    INCREMENT BY 1
    NO MINVALUE
    NO MAXVALUE
    CACHE 1;


--
-- Name: ec_quarantines_id_seq; Type: SEQUENCE OWNED BY; Schema: public; Owner: -
--

ALTER SEQUENCE public.ec_quarantines_id_seq OWNED BY public.ec_quarantines.id;


--
-- Name: ec_runs; Type: TABLE; Schema: public; Owner: -
--

CREATE TABLE public.ec_runs (
    id bigint NOT NULL,
    incident_id character varying(32),
    policy_name character varying(96),
    mode character varying(16),
    status character varying(16),
    session_id character varying(64),
    steps bigint,
    tools bigint,
    writes bigint,
    attempt bigint,
    skipped text,
    summary text,
    error character varying(512),
    operator character varying(64),
    started_at timestamp with time zone,
    finished_at timestamp with time zone
);


--
-- Name: ec_runs_id_seq; Type: SEQUENCE; Schema: public; Owner: -
--

CREATE SEQUENCE public.ec_runs_id_seq
    START WITH 1
    INCREMENT BY 1
    NO MINVALUE
    NO MAXVALUE
    CACHE 1;


--
-- Name: ec_runs_id_seq; Type: SEQUENCE OWNED BY; Schema: public; Owner: -
--

ALTER SEQUENCE public.ec_runs_id_seq OWNED BY public.ec_runs.id;


--
-- Name: ec_settings; Type: TABLE; Schema: public; Owner: -
--

CREATE TABLE public.ec_settings (
    key character varying(128) NOT NULL,
    value text,
    updated_at timestamp with time zone
);


--
-- Name: ec_signal_queue; Type: TABLE; Schema: public; Owner: -
--

CREATE TABLE public.ec_signal_queue (
    id bigint NOT NULL,
    agent_id character varying(128) NOT NULL,
    signal_id character varying(32) NOT NULL,
    kind character varying(16) NOT NULL,
    family character varying(64) NOT NULL,
    fingerprint character varying(128) NOT NULL,
    subject character varying(256) NOT NULL,
    severity character varying(16) NOT NULL,
    message character varying(512),
    evidence_json text,
    tags character varying(256),
    observed_at timestamp with time zone,
    create_time timestamp with time zone
);


--
-- Name: ec_signal_queue_id_seq; Type: SEQUENCE; Schema: public; Owner: -
--

CREATE SEQUENCE public.ec_signal_queue_id_seq
    START WITH 1
    INCREMENT BY 1
    NO MINVALUE
    NO MAXVALUE
    CACHE 1;


--
-- Name: ec_signal_queue_id_seq; Type: SEQUENCE OWNED BY; Schema: public; Owner: -
--

ALTER SEQUENCE public.ec_signal_queue_id_seq OWNED BY public.ec_signal_queue.id;


--
-- Name: ec_signals; Type: TABLE; Schema: public; Owner: -
--

CREATE TABLE public.ec_signals (
    id character varying(32) NOT NULL,
    agent_id character varying(128),
    agent_name character varying(128),
    kind character varying(16),
    source character varying(64),
    subject character varying(256),
    severity character varying(16),
    fingerprint character varying(128),
    family character varying(64),
    dedup_key character varying(192),
    message character varying(512),
    deviation numeric,
    evidence text,
    tags character varying(256),
    incident_id character varying(32),
    observed_at timestamp with time zone,
    created_at timestamp with time zone
);


--
-- Name: maintenance_windows; Type: TABLE; Schema: public; Owner: -
--

CREATE TABLE public.maintenance_windows (
    id bigint NOT NULL,
    agent_id character varying(128),
    target_id character varying(128),
    starts_at timestamp with time zone,
    ends_at timestamp with time zone,
    reason text,
    created_by character varying(128),
    created_at timestamp with time zone
);


--
-- Name: maintenance_windows_id_seq; Type: SEQUENCE; Schema: public; Owner: -
--

CREATE SEQUENCE public.maintenance_windows_id_seq
    START WITH 1
    INCREMENT BY 1
    NO MINVALUE
    NO MAXVALUE
    CACHE 1;


--
-- Name: maintenance_windows_id_seq; Type: SEQUENCE OWNED BY; Schema: public; Owner: -
--

ALTER SEQUENCE public.maintenance_windows_id_seq OWNED BY public.maintenance_windows.id;


--
-- Name: metric_receipts; Type: TABLE; Schema: public; Owner: -
--

CREATE TABLE public.metric_receipts (
    id bigint NOT NULL,
    agent_id character varying(128),
    sequence bigint,
    created_at timestamp with time zone
);


--
-- Name: metric_receipts_id_seq; Type: SEQUENCE; Schema: public; Owner: -
--

CREATE SEQUENCE public.metric_receipts_id_seq
    START WITH 1
    INCREMENT BY 1
    NO MINVALUE
    NO MAXVALUE
    CACHE 1;


--
-- Name: metric_receipts_id_seq; Type: SEQUENCE OWNED BY; Schema: public; Owner: -
--

ALTER SEQUENCE public.metric_receipts_id_seq OWNED BY public.metric_receipts.id;


--
-- Name: outbox_events; Type: TABLE; Schema: public; Owner: -
--

CREATE TABLE public.outbox_events (
    id bigint NOT NULL,
    topic character varying(64),
    key character varying(256),
    payload_json jsonb,
    available_at timestamp with time zone,
    claimed_at timestamp with time zone,
    created_at timestamp with time zone
);


--
-- Name: outbox_events_id_seq; Type: SEQUENCE; Schema: public; Owner: -
--

CREATE SEQUENCE public.outbox_events_id_seq
    START WITH 1
    INCREMENT BY 1
    NO MINVALUE
    NO MAXVALUE
    CACHE 1;


--
-- Name: outbox_events_id_seq; Type: SEQUENCE OWNED BY; Schema: public; Owner: -
--

ALTER SEQUENCE public.outbox_events_id_seq OWNED BY public.outbox_events.id;


--
-- Name: rdp_sessions; Type: TABLE; Schema: public; Owner: -
--

CREATE TABLE public.rdp_sessions (
    id bigint NOT NULL,
    agent_id character varying(128),
    operator character varying(128),
    username character varying(128),
    guac_connection_id character varying(128),
    status character varying(16),
    started_at timestamp with time zone,
    ended_at timestamp with time zone,
    protocol character varying(16) DEFAULT ''::character varying,
    client_ip character varying(64) DEFAULT ''::character varying,
    close_reason character varying(255) DEFAULT ''::character varying,
    recording_path character varying(512) DEFAULT ''::character varying,
    bytes_in bigint DEFAULT 0,
    bytes_out bigint DEFAULT 0,
    duration_sec bigint DEFAULT 0
);


--
-- Name: rdp_sessions_id_seq; Type: SEQUENCE; Schema: public; Owner: -
--

CREATE SEQUENCE public.rdp_sessions_id_seq
    START WITH 1
    INCREMENT BY 1
    NO MINVALUE
    NO MAXVALUE
    CACHE 1;


--
-- Name: rdp_sessions_id_seq; Type: SEQUENCE OWNED BY; Schema: public; Owner: -
--

ALTER SEQUENCE public.rdp_sessions_id_seq OWNED BY public.rdp_sessions.id;


--
-- Name: remote_endpoints; Type: TABLE; Schema: public; Owner: -
--

CREATE TABLE public.remote_endpoints (
    id bigint NOT NULL,
    agent_id character varying(128),
    protocol character varying(16),
    host character varying(255),
    port bigint,
    username character varying(128),
    auth_type character varying(16),
    secret_cipher text,
    passphrase_cipher text,
    enabled boolean,
    remark character varying(255),
    created_by bigint,
    updated_by bigint,
    created_at timestamp with time zone,
    updated_at timestamp with time zone
);


--
-- Name: remote_endpoints_id_seq; Type: SEQUENCE; Schema: public; Owner: -
--

CREATE SEQUENCE public.remote_endpoints_id_seq
    START WITH 1
    INCREMENT BY 1
    NO MINVALUE
    NO MAXVALUE
    CACHE 1;


--
-- Name: remote_endpoints_id_seq; Type: SEQUENCE OWNED BY; Schema: public; Owner: -
--

ALTER SEQUENCE public.remote_endpoints_id_seq OWNED BY public.remote_endpoints.id;


--
-- Name: sa_ai_approvals; Type: TABLE; Schema: public; Owner: -
--

CREATE TABLE public.sa_ai_approvals (
    id character varying(128) NOT NULL,
    run_id character varying(64) DEFAULT ''::character varying NOT NULL,
    tool character varying(128) NOT NULL,
    command character varying(1024) DEFAULT ''::character varying NOT NULL,
    summary character varying(1024) DEFAULT ''::character varying NOT NULL,
    target character varying(128) DEFAULT ''::character varying NOT NULL,
    level character varying(16) DEFAULT ''::character varying NOT NULL,
    reasons_json text,
    status character varying(16) DEFAULT 'pending'::character varying NOT NULL,
    operator character varying(64) DEFAULT ''::character varying NOT NULL,
    expires_at timestamp with time zone,
    decided_at timestamp with time zone,
    create_time timestamp with time zone
);


--
-- Name: sa_ai_chat_messages; Type: TABLE; Schema: public; Owner: -
--

CREATE TABLE public.sa_ai_chat_messages (
    id bigint NOT NULL,
    run_id character varying(64) DEFAULT ''::character varying NOT NULL,
    session_kind character varying(16) DEFAULT ''::character varying NOT NULL,
    session_key character varying(128) DEFAULT ''::character varying NOT NULL,
    role character varying(16) NOT NULL,
    content text,
    meta text,
    create_time timestamp with time zone,
    agent_id character varying(128) DEFAULT ''::character varying NOT NULL
);


--
-- Name: sa_ai_chat_messages_id_seq; Type: SEQUENCE; Schema: public; Owner: -
--

CREATE SEQUENCE public.sa_ai_chat_messages_id_seq
    START WITH 1
    INCREMENT BY 1
    NO MINVALUE
    NO MAXVALUE
    CACHE 1;


--
-- Name: sa_ai_chat_messages_id_seq; Type: SEQUENCE OWNED BY; Schema: public; Owner: -
--

ALTER SEQUENCE public.sa_ai_chat_messages_id_seq OWNED BY public.sa_ai_chat_messages.id;


--
-- Name: sa_ai_mcp_servers; Type: TABLE; Schema: public; Owner: -
--

CREATE TABLE public.sa_ai_mcp_servers (
    id bigint NOT NULL,
    name character varying(64) NOT NULL,
    url character varying(512) NOT NULL,
    headers_json text,
    timeout_seconds bigint DEFAULT 30 NOT NULL,
    enabled boolean DEFAULT true NOT NULL,
    remark character varying(500) DEFAULT ''::character varying NOT NULL,
    create_time timestamp with time zone,
    update_time timestamp with time zone,
    headers_cipher text,
    has_headers boolean DEFAULT false NOT NULL
);


--
-- Name: sa_ai_mcp_servers_id_seq; Type: SEQUENCE; Schema: public; Owner: -
--

CREATE SEQUENCE public.sa_ai_mcp_servers_id_seq
    START WITH 1
    INCREMENT BY 1
    NO MINVALUE
    NO MAXVALUE
    CACHE 1;


--
-- Name: sa_ai_mcp_servers_id_seq; Type: SEQUENCE OWNED BY; Schema: public; Owner: -
--

ALTER SEQUENCE public.sa_ai_mcp_servers_id_seq OWNED BY public.sa_ai_mcp_servers.id;


--
-- Name: sa_ai_models; Type: TABLE; Schema: public; Owner: -
--

CREATE TABLE public.sa_ai_models (
    id bigint NOT NULL,
    provider_id bigint NOT NULL,
    name character varying(256) NOT NULL,
    display_name character varying(256) DEFAULT ''::character varying NOT NULL,
    enabled boolean DEFAULT true NOT NULL,
    manual boolean DEFAULT false NOT NULL,
    reasoning_disabled boolean DEFAULT false NOT NULL,
    reasoning_levels character varying(256) DEFAULT ''::character varying NOT NULL,
    reasoning_default character varying(64) DEFAULT ''::character varying NOT NULL,
    create_time timestamp with time zone,
    update_time timestamp with time zone
);


--
-- Name: sa_ai_models_id_seq; Type: SEQUENCE; Schema: public; Owner: -
--

CREATE SEQUENCE public.sa_ai_models_id_seq
    START WITH 1
    INCREMENT BY 1
    NO MINVALUE
    NO MAXVALUE
    CACHE 1;


--
-- Name: sa_ai_models_id_seq; Type: SEQUENCE OWNED BY; Schema: public; Owner: -
--

ALTER SEQUENCE public.sa_ai_models_id_seq OWNED BY public.sa_ai_models.id;


--
-- Name: sa_ai_providers; Type: TABLE; Schema: public; Owner: -
--

CREATE TABLE public.sa_ai_providers (
    id bigint NOT NULL,
    name character varying(128) NOT NULL,
    kind character varying(32) NOT NULL,
    base_url character varying(512) DEFAULT ''::character varying NOT NULL,
    models_url character varying(512) DEFAULT ''::character varying NOT NULL,
    proxy_url character varying(512) DEFAULT ''::character varying NOT NULL,
    auth_style character varying(16) DEFAULT ''::character varying NOT NULL,
    api_format character varying(16) DEFAULT ''::character varying NOT NULL,
    api_key_cipher character varying(1024) DEFAULT ''::character varying NOT NULL,
    has_key boolean DEFAULT false NOT NULL,
    enabled boolean DEFAULT true NOT NULL,
    models_refreshed_at timestamp with time zone,
    models_invalidated boolean DEFAULT false NOT NULL,
    remark character varying(500) DEFAULT ''::character varying NOT NULL,
    created_by character varying(64) DEFAULT ''::character varying NOT NULL,
    create_time timestamp with time zone,
    updated_by character varying(64) DEFAULT ''::character varying NOT NULL,
    update_time timestamp with time zone
);


--
-- Name: sa_ai_providers_id_seq; Type: SEQUENCE; Schema: public; Owner: -
--

CREATE SEQUENCE public.sa_ai_providers_id_seq
    START WITH 1
    INCREMENT BY 1
    NO MINVALUE
    NO MAXVALUE
    CACHE 1;


--
-- Name: sa_ai_providers_id_seq; Type: SEQUENCE OWNED BY; Schema: public; Owner: -
--

ALTER SEQUENCE public.sa_ai_providers_id_seq OWNED BY public.sa_ai_providers.id;


--
-- Name: sa_ai_reports; Type: TABLE; Schema: public; Owner: -
--

CREATE TABLE public.sa_ai_reports (
    id bigint NOT NULL,
    alert_id bigint NOT NULL,
    agent_id character varying(128) DEFAULT ''::character varying NOT NULL,
    metric_key character varying(64) DEFAULT ''::character varying NOT NULL,
    severity character varying(16) DEFAULT ''::character varying NOT NULL,
    source character varying(16) DEFAULT 'manual'::character varying NOT NULL,
    summary text,
    model character varying(256) DEFAULT ''::character varying NOT NULL,
    tokens_in bigint DEFAULT 0 NOT NULL,
    tokens_out bigint DEFAULT 0 NOT NULL,
    create_time timestamp with time zone
);


--
-- Name: sa_ai_reports_id_seq; Type: SEQUENCE; Schema: public; Owner: -
--

CREATE SEQUENCE public.sa_ai_reports_id_seq
    START WITH 1
    INCREMENT BY 1
    NO MINVALUE
    NO MAXVALUE
    CACHE 1;


--
-- Name: sa_ai_reports_id_seq; Type: SEQUENCE OWNED BY; Schema: public; Owner: -
--

ALTER SEQUENCE public.sa_ai_reports_id_seq OWNED BY public.sa_ai_reports.id;


--
-- Name: sa_ai_settings; Type: TABLE; Schema: public; Owner: -
--

CREATE TABLE public.sa_ai_settings (
    key character varying(64) NOT NULL,
    value character varying(512) DEFAULT ''::character varying NOT NULL,
    update_time timestamp with time zone
);


--
-- Name: sa_job; Type: TABLE; Schema: public; Owner: -
--

CREATE TABLE public.sa_job (
    id bigint NOT NULL,
    job_name character varying(64) NOT NULL,
    job_group character varying(64) DEFAULT 'DEFAULT'::character varying NOT NULL,
    invoke_target character varying(500) NOT NULL,
    cron_expression character varying(255),
    misfire_policy character varying(20) DEFAULT '3'::character varying,
    concurrent character varying(1) DEFAULT '1'::character varying,
    status character varying(1) DEFAULT '0'::character varying NOT NULL,
    remark character varying(500),
    del_flag character varying(1) DEFAULT '0'::character varying NOT NULL,
    create_by character varying(64) DEFAULT ''::character varying NOT NULL,
    create_time timestamp with time zone,
    update_by character varying(64) DEFAULT ''::character varying NOT NULL,
    update_time timestamp with time zone,
    job_id bigint NOT NULL,
    agent_prompt text,
    agent_max_steps bigint DEFAULT 12 NOT NULL,
    agent_timeout_seconds bigint DEFAULT 600 NOT NULL,
    fail_count bigint DEFAULT 0 NOT NULL,
    last_report character varying(512) DEFAULT ''::character varying NOT NULL,
    last_status character varying(16) DEFAULT ''::character varying NOT NULL,
    last_run_at timestamp with time zone,
    skipped_tools character varying(512) DEFAULT ''::character varying NOT NULL
);


--
-- Name: sa_job_id_seq; Type: SEQUENCE; Schema: public; Owner: -
--

CREATE SEQUENCE public.sa_job_id_seq
    START WITH 1
    INCREMENT BY 1
    NO MINVALUE
    NO MAXVALUE
    CACHE 1;


--
-- Name: sa_job_id_seq; Type: SEQUENCE OWNED BY; Schema: public; Owner: -
--

ALTER SEQUENCE public.sa_job_id_seq OWNED BY public.sa_job.id;


--
-- Name: sa_job_job_id_seq; Type: SEQUENCE; Schema: public; Owner: -
--

CREATE SEQUENCE public.sa_job_job_id_seq
    START WITH 1
    INCREMENT BY 1
    NO MINVALUE
    NO MAXVALUE
    CACHE 1;


--
-- Name: sa_job_job_id_seq; Type: SEQUENCE OWNED BY; Schema: public; Owner: -
--

ALTER SEQUENCE public.sa_job_job_id_seq OWNED BY public.sa_job.job_id;


--
-- Name: sa_job_log; Type: TABLE; Schema: public; Owner: -
--

CREATE TABLE public.sa_job_log (
    id bigint NOT NULL,
    job_name character varying(64) NOT NULL,
    job_group character varying(64) NOT NULL,
    invoke_target character varying(500) NOT NULL,
    job_message character varying(500),
    status character varying(1) DEFAULT '0'::character varying NOT NULL,
    exception_info character varying(2000),
    create_time timestamp with time zone
);


--
-- Name: sa_job_log_id_seq; Type: SEQUENCE; Schema: public; Owner: -
--

CREATE SEQUENCE public.sa_job_log_id_seq
    START WITH 1
    INCREMENT BY 1
    NO MINVALUE
    NO MAXVALUE
    CACHE 1;


--
-- Name: sa_job_log_id_seq; Type: SEQUENCE OWNED BY; Schema: public; Owner: -
--

ALTER SEQUENCE public.sa_job_log_id_seq OWNED BY public.sa_job_log.id;


--
-- Name: sa_system_attachment; Type: TABLE; Schema: public; Owner: -
--

CREATE TABLE public.sa_system_attachment (
    id integer NOT NULL,
    category_id integer DEFAULT 0,
    storage_mode integer DEFAULT 1,
    origin_name character varying(255),
    object_name character varying(255) NOT NULL,
    hash character varying(64),
    mime_type character varying(255),
    storage_path character varying(512) NOT NULL,
    suffix character varying(10),
    size_byte integer,
    size_info character varying(50),
    url character varying(1024) NOT NULL,
    remark character varying(255),
    created_by integer,
    updated_by integer,
    create_time timestamp without time zone,
    update_time timestamp without time zone,
    delete_time timestamp without time zone
);


--
-- Name: sa_system_attachment_id_seq; Type: SEQUENCE; Schema: public; Owner: -
--

ALTER TABLE public.sa_system_attachment ALTER COLUMN id ADD GENERATED BY DEFAULT AS IDENTITY (
    SEQUENCE NAME public.sa_system_attachment_id_seq
    START WITH 1
    INCREMENT BY 1
    NO MINVALUE
    NO MAXVALUE
    CACHE 1
);


--
-- Name: sa_system_category; Type: TABLE; Schema: public; Owner: -
--

CREATE TABLE public.sa_system_category (
    id integer NOT NULL,
    parent_id integer DEFAULT 0 NOT NULL,
    level character varying(255),
    category_name character varying(100) DEFAULT ''::character varying NOT NULL,
    sort integer DEFAULT 0 NOT NULL,
    status integer DEFAULT 1,
    remark character varying(255),
    created_by integer,
    updated_by integer,
    create_time timestamp without time zone,
    update_time timestamp without time zone,
    delete_time timestamp without time zone
);


--
-- Name: sa_system_category_id_seq; Type: SEQUENCE; Schema: public; Owner: -
--

ALTER TABLE public.sa_system_category ALTER COLUMN id ADD GENERATED BY DEFAULT AS IDENTITY (
    SEQUENCE NAME public.sa_system_category_id_seq
    START WITH 1
    INCREMENT BY 1
    NO MINVALUE
    NO MAXVALUE
    CACHE 1
);


--
-- Name: sa_system_config; Type: TABLE; Schema: public; Owner: -
--

CREATE TABLE public.sa_system_config (
    id integer NOT NULL,
    group_id integer,
    key character varying(32) NOT NULL,
    value text,
    name character varying(255),
    input_type character varying(32),
    config_select_data character varying(500),
    sort integer DEFAULT 0,
    remark character varying(255),
    created_by integer,
    updated_by integer,
    create_time timestamp without time zone,
    update_time timestamp without time zone,
    delete_time timestamp without time zone
);


--
-- Name: sa_system_config_group; Type: TABLE; Schema: public; Owner: -
--

CREATE TABLE public.sa_system_config_group (
    id integer NOT NULL,
    name character varying(50),
    code character varying(100),
    remark character varying(255),
    created_by integer,
    updated_by integer,
    create_time timestamp without time zone,
    update_time timestamp without time zone,
    delete_time timestamp without time zone
);


--
-- Name: sa_system_config_group_id_seq; Type: SEQUENCE; Schema: public; Owner: -
--

ALTER TABLE public.sa_system_config_group ALTER COLUMN id ADD GENERATED BY DEFAULT AS IDENTITY (
    SEQUENCE NAME public.sa_system_config_group_id_seq
    START WITH 1
    INCREMENT BY 1
    NO MINVALUE
    NO MAXVALUE
    CACHE 1
);


--
-- Name: sa_system_config_id_seq; Type: SEQUENCE; Schema: public; Owner: -
--

ALTER TABLE public.sa_system_config ALTER COLUMN id ADD GENERATED BY DEFAULT AS IDENTITY (
    SEQUENCE NAME public.sa_system_config_id_seq
    START WITH 1
    INCREMENT BY 1
    NO MINVALUE
    NO MAXVALUE
    CACHE 1
);


--
-- Name: sa_system_dept; Type: TABLE; Schema: public; Owner: -
--

CREATE TABLE public.sa_system_dept (
    id integer NOT NULL,
    parent_id integer DEFAULT 0,
    name character varying(64) NOT NULL,
    code character varying(64),
    leader_id integer,
    level character varying(255) DEFAULT ''::character varying,
    tenant_id integer DEFAULT 0 NOT NULL,
    sort integer DEFAULT 0,
    status integer DEFAULT 1,
    remark character varying(255),
    created_by integer,
    updated_by integer,
    create_time timestamp without time zone,
    update_time timestamp without time zone,
    delete_time timestamp without time zone
);


--
-- Name: sa_system_dept_id_seq; Type: SEQUENCE; Schema: public; Owner: -
--

ALTER TABLE public.sa_system_dept ALTER COLUMN id ADD GENERATED BY DEFAULT AS IDENTITY (
    SEQUENCE NAME public.sa_system_dept_id_seq
    START WITH 1
    INCREMENT BY 1
    NO MINVALUE
    NO MAXVALUE
    CACHE 1
);


--
-- Name: sa_system_dict_data; Type: TABLE; Schema: public; Owner: -
--

CREATE TABLE public.sa_system_dict_data (
    id integer NOT NULL,
    type_id integer,
    label character varying(50),
    value character varying(100),
    color character varying(50),
    code character varying(100),
    tag_type character varying(10),
    sort integer DEFAULT 0,
    status integer DEFAULT 1,
    remark character varying(255),
    created_by integer,
    updated_by integer,
    create_time timestamp without time zone,
    update_time timestamp without time zone,
    delete_time timestamp without time zone
);


--
-- Name: sa_system_dict_data_id_seq; Type: SEQUENCE; Schema: public; Owner: -
--

ALTER TABLE public.sa_system_dict_data ALTER COLUMN id ADD GENERATED BY DEFAULT AS IDENTITY (
    SEQUENCE NAME public.sa_system_dict_data_id_seq
    START WITH 1
    INCREMENT BY 1
    NO MINVALUE
    NO MAXVALUE
    CACHE 1
);


--
-- Name: sa_system_dict_type; Type: TABLE; Schema: public; Owner: -
--

CREATE TABLE public.sa_system_dict_type (
    id integer NOT NULL,
    name character varying(50),
    code character varying(100),
    status integer DEFAULT 1,
    remark character varying(255),
    created_by integer,
    updated_by integer,
    create_time timestamp without time zone,
    update_time timestamp without time zone,
    delete_time timestamp without time zone
);


--
-- Name: sa_system_dict_type_id_seq; Type: SEQUENCE; Schema: public; Owner: -
--

ALTER TABLE public.sa_system_dict_type ALTER COLUMN id ADD GENERATED BY DEFAULT AS IDENTITY (
    SEQUENCE NAME public.sa_system_dict_type_id_seq
    START WITH 1
    INCREMENT BY 1
    NO MINVALUE
    NO MAXVALUE
    CACHE 1
);


--
-- Name: sa_system_login_log; Type: TABLE; Schema: public; Owner: -
--

CREATE TABLE public.sa_system_login_log (
    id integer NOT NULL,
    username character varying(20),
    ip character varying(45),
    ip_location character varying(255),
    os character varying(50),
    browser character varying(50),
    status integer DEFAULT 1,
    message character varying(50),
    login_time timestamp without time zone,
    remark character varying(255),
    created_by integer,
    updated_by integer,
    create_time timestamp without time zone,
    update_time timestamp without time zone,
    delete_time timestamp without time zone
);


--
-- Name: sa_system_login_log_id_seq; Type: SEQUENCE; Schema: public; Owner: -
--

ALTER TABLE public.sa_system_login_log ALTER COLUMN id ADD GENERATED BY DEFAULT AS IDENTITY (
    SEQUENCE NAME public.sa_system_login_log_id_seq
    START WITH 1
    INCREMENT BY 1
    NO MINVALUE
    NO MAXVALUE
    CACHE 1
);


--
-- Name: sa_system_menu; Type: TABLE; Schema: public; Owner: -
--

CREATE TABLE public.sa_system_menu (
    id integer NOT NULL,
    parent_id integer DEFAULT 0,
    name character varying(64) NOT NULL,
    code character varying(64),
    slug character varying(100),
    type integer DEFAULT 1 NOT NULL,
    path character varying(255),
    component character varying(255),
    method character varying(10),
    icon character varying(64),
    sort integer DEFAULT 100,
    link_url character varying(255),
    is_iframe integer DEFAULT 2,
    is_keep_alive integer DEFAULT 2,
    is_hidden integer DEFAULT 2,
    is_fixed_tab integer DEFAULT 2,
    is_full_page integer DEFAULT 2,
    is_always_show integer DEFAULT 2,
    redirect character varying(255),
    params text,
    generate_id integer DEFAULT 0,
    generate_key character varying(255),
    status integer DEFAULT 1,
    remark character varying(255),
    created_by integer,
    updated_by integer,
    create_time timestamp without time zone,
    update_time timestamp without time zone,
    delete_time timestamp without time zone
);


--
-- Name: sa_system_menu_id_seq; Type: SEQUENCE; Schema: public; Owner: -
--

ALTER TABLE public.sa_system_menu ALTER COLUMN id ADD GENERATED BY DEFAULT AS IDENTITY (
    SEQUENCE NAME public.sa_system_menu_id_seq
    START WITH 1
    INCREMENT BY 1
    NO MINVALUE
    NO MAXVALUE
    CACHE 1
);


--
-- Name: sa_system_meta; Type: TABLE; Schema: public; Owner: -
--

CREATE TABLE public.sa_system_meta (
    key character varying(64) NOT NULL,
    value character varying(255),
    remark character varying(255),
    update_time timestamp without time zone
);


--
-- Name: sa_system_notice; Type: TABLE; Schema: public; Owner: -
--

CREATE TABLE public.sa_system_notice (
    id integer NOT NULL,
    title character varying(100) DEFAULT ''::character varying NOT NULL,
    type integer DEFAULT 1 NOT NULL,
    content text,
    status integer DEFAULT 1 NOT NULL,
    level character varying(20),
    publish_status integer DEFAULT 0 NOT NULL,
    target_type integer DEFAULT 1 NOT NULL,
    target_users text,
    publisher_id integer,
    publish_time timestamp without time zone,
    revoke_time timestamp without time zone,
    remark character varying(255) DEFAULT ''::character varying NOT NULL,
    created_by integer,
    updated_by integer,
    create_time timestamp without time zone,
    update_time timestamp without time zone,
    delete_time timestamp without time zone
);


--
-- Name: sa_system_notice_id_seq; Type: SEQUENCE; Schema: public; Owner: -
--

ALTER TABLE public.sa_system_notice ALTER COLUMN id ADD GENERATED BY DEFAULT AS IDENTITY (
    SEQUENCE NAME public.sa_system_notice_id_seq
    START WITH 1
    INCREMENT BY 1
    NO MINVALUE
    NO MAXVALUE
    CACHE 1
);


--
-- Name: sa_system_notice_read; Type: TABLE; Schema: public; Owner: -
--

CREATE TABLE public.sa_system_notice_read (
    id integer NOT NULL,
    notice_id integer NOT NULL,
    user_id integer NOT NULL,
    read_time timestamp without time zone,
    create_time timestamp without time zone
);


--
-- Name: sa_system_notice_read_id_seq; Type: SEQUENCE; Schema: public; Owner: -
--

ALTER TABLE public.sa_system_notice_read ALTER COLUMN id ADD GENERATED BY DEFAULT AS IDENTITY (
    SEQUENCE NAME public.sa_system_notice_read_id_seq
    START WITH 1
    INCREMENT BY 1
    NO MINVALUE
    NO MAXVALUE
    CACHE 1
);


--
-- Name: sa_system_oper_log; Type: TABLE; Schema: public; Owner: -
--

CREATE TABLE public.sa_system_oper_log (
    id integer NOT NULL,
    username character varying(20),
    app character varying(50),
    method character varying(20),
    router character varying(500),
    service_name character varying(64),
    ip character varying(45),
    ip_location character varying(255),
    request_data text,
    duration character varying(20),
    action_type character varying(20),
    operator_id integer,
    device character varying(50),
    browser character varying(50),
    os character varying(50),
    status integer,
    error_msg character varying(500),
    remark character varying(255),
    created_by integer,
    updated_by integer,
    create_time timestamp without time zone,
    update_time timestamp without time zone,
    delete_time timestamp without time zone
);


--
-- Name: sa_system_oper_log_id_seq; Type: SEQUENCE; Schema: public; Owner: -
--

ALTER TABLE public.sa_system_oper_log ALTER COLUMN id ADD GENERATED BY DEFAULT AS IDENTITY (
    SEQUENCE NAME public.sa_system_oper_log_id_seq
    START WITH 1
    INCREMENT BY 1
    NO MINVALUE
    NO MAXVALUE
    CACHE 1
);


--
-- Name: sa_system_post; Type: TABLE; Schema: public; Owner: -
--

CREATE TABLE public.sa_system_post (
    id integer NOT NULL,
    name character varying(50),
    code character varying(100),
    sort integer DEFAULT 0,
    status integer DEFAULT 1,
    tenant_id integer DEFAULT 0 NOT NULL,
    remark character varying(255),
    created_by integer,
    updated_by integer,
    create_time timestamp without time zone,
    update_time timestamp without time zone,
    delete_time timestamp without time zone
);


--
-- Name: sa_system_post_id_seq; Type: SEQUENCE; Schema: public; Owner: -
--

ALTER TABLE public.sa_system_post ALTER COLUMN id ADD GENERATED BY DEFAULT AS IDENTITY (
    SEQUENCE NAME public.sa_system_post_id_seq
    START WITH 1
    INCREMENT BY 1
    NO MINVALUE
    NO MAXVALUE
    CACHE 1
);


--
-- Name: sa_system_refresh_token; Type: TABLE; Schema: public; Owner: -
--

CREATE TABLE public.sa_system_refresh_token (
    id character varying(64) NOT NULL,
    user_id integer NOT NULL,
    token_hash character varying(128) NOT NULL,
    expires_at timestamp without time zone NOT NULL,
    revoked_at timestamp without time zone,
    created_at timestamp without time zone,
    ip character varying(45),
    ip_location character varying(255),
    device character varying(32),
    os character varying(50),
    browser character varying(50),
    last_active_at timestamp without time zone
);


--
-- Name: sa_system_role; Type: TABLE; Schema: public; Owner: -
--

CREATE TABLE public.sa_system_role (
    id integer NOT NULL,
    parent_id integer DEFAULT 0 NOT NULL,
    name character varying(64) NOT NULL,
    code character varying(64) NOT NULL,
    level integer DEFAULT 1,
    data_scope integer DEFAULT 1,
    remark character varying(255),
    sort integer DEFAULT 100,
    tenant_id integer DEFAULT 0 NOT NULL,
    status integer DEFAULT 1,
    created_by integer,
    updated_by integer,
    create_time timestamp without time zone,
    update_time timestamp without time zone,
    delete_time timestamp without time zone
);


--
-- Name: sa_system_role_dept; Type: TABLE; Schema: public; Owner: -
--

CREATE TABLE public.sa_system_role_dept (
    id integer NOT NULL,
    role_id integer NOT NULL,
    dept_id integer NOT NULL
);


--
-- Name: sa_system_role_dept_id_seq; Type: SEQUENCE; Schema: public; Owner: -
--

ALTER TABLE public.sa_system_role_dept ALTER COLUMN id ADD GENERATED BY DEFAULT AS IDENTITY (
    SEQUENCE NAME public.sa_system_role_dept_id_seq
    START WITH 1
    INCREMENT BY 1
    NO MINVALUE
    NO MAXVALUE
    CACHE 1
);


--
-- Name: sa_system_role_id_seq; Type: SEQUENCE; Schema: public; Owner: -
--

ALTER TABLE public.sa_system_role ALTER COLUMN id ADD GENERATED BY DEFAULT AS IDENTITY (
    SEQUENCE NAME public.sa_system_role_id_seq
    START WITH 1
    INCREMENT BY 1
    NO MINVALUE
    NO MAXVALUE
    CACHE 1
);


--
-- Name: sa_system_role_menu; Type: TABLE; Schema: public; Owner: -
--

CREATE TABLE public.sa_system_role_menu (
    id integer NOT NULL,
    role_id integer NOT NULL,
    menu_id integer NOT NULL
);


--
-- Name: sa_system_role_menu_id_seq; Type: SEQUENCE; Schema: public; Owner: -
--

ALTER TABLE public.sa_system_role_menu ALTER COLUMN id ADD GENERATED BY DEFAULT AS IDENTITY (
    SEQUENCE NAME public.sa_system_role_menu_id_seq
    START WITH 1
    INCREMENT BY 1
    NO MINVALUE
    NO MAXVALUE
    CACHE 1
);


--
-- Name: sa_system_tenant; Type: TABLE; Schema: public; Owner: -
--

CREATE TABLE public.sa_system_tenant (
    id integer NOT NULL,
    tenant_name character varying(100) NOT NULL,
    tenant_code character varying(50) NOT NULL,
    contact_name character varying(50),
    contact_phone character varying(20),
    contact_email character varying(100),
    address character varying(255),
    logo_url character varying(255),
    status integer DEFAULT 1 NOT NULL,
    expire_time timestamp without time zone,
    max_users integer DEFAULT 0 NOT NULL,
    max_depts integer DEFAULT 0 NOT NULL,
    max_roles integer DEFAULT 0 NOT NULL,
    remark character varying(500),
    created_by integer DEFAULT 0 NOT NULL,
    updated_by integer DEFAULT 0 NOT NULL,
    create_time timestamp without time zone,
    update_time timestamp without time zone,
    delete_time timestamp without time zone
);


--
-- Name: sa_system_tenant_id_seq; Type: SEQUENCE; Schema: public; Owner: -
--

ALTER TABLE public.sa_system_tenant ALTER COLUMN id ADD GENERATED BY DEFAULT AS IDENTITY (
    SEQUENCE NAME public.sa_system_tenant_id_seq
    START WITH 1
    INCREMENT BY 1
    NO MINVALUE
    NO MAXVALUE
    CACHE 1
);


--
-- Name: sa_system_user; Type: TABLE; Schema: public; Owner: -
--

CREATE TABLE public.sa_system_user (
    id integer NOT NULL,
    username character varying(64) NOT NULL,
    password character varying(255) NOT NULL,
    realname character varying(64),
    gender character varying(10) DEFAULT '0'::character varying,
    avatar character varying(255) DEFAULT ''::character varying NOT NULL,
    email character varying(128),
    phone character varying(20),
    signed character varying(255),
    dashboard character varying(255) DEFAULT 'work'::character varying,
    dept_id integer,
    is_super integer DEFAULT 0,
    status integer DEFAULT 1,
    remark character varying(255),
    login_time timestamp without time zone,
    login_ip character varying(45),
    created_by integer,
    updated_by integer,
    create_time timestamp without time zone,
    update_time timestamp without time zone,
    delete_time timestamp without time zone
);


--
-- Name: sa_system_user_dept; Type: TABLE; Schema: public; Owner: -
--

CREATE TABLE public.sa_system_user_dept (
    id integer NOT NULL,
    tenant_id integer DEFAULT 0 NOT NULL,
    user_id integer NOT NULL,
    dept_id integer NOT NULL,
    created_by integer,
    updated_by integer,
    create_time timestamp without time zone,
    update_time timestamp without time zone,
    delete_time timestamp without time zone
);


--
-- Name: sa_system_user_dept_id_seq; Type: SEQUENCE; Schema: public; Owner: -
--

ALTER TABLE public.sa_system_user_dept ALTER COLUMN id ADD GENERATED BY DEFAULT AS IDENTITY (
    SEQUENCE NAME public.sa_system_user_dept_id_seq
    START WITH 1
    INCREMENT BY 1
    NO MINVALUE
    NO MAXVALUE
    CACHE 1
);


--
-- Name: sa_system_user_id_seq; Type: SEQUENCE; Schema: public; Owner: -
--

ALTER TABLE public.sa_system_user ALTER COLUMN id ADD GENERATED BY DEFAULT AS IDENTITY (
    SEQUENCE NAME public.sa_system_user_id_seq
    START WITH 1
    INCREMENT BY 1
    NO MINVALUE
    NO MAXVALUE
    CACHE 1
);


--
-- Name: sa_system_user_menu; Type: TABLE; Schema: public; Owner: -
--

CREATE TABLE public.sa_system_user_menu (
    id integer NOT NULL,
    user_id integer NOT NULL,
    menu_id integer NOT NULL,
    tenant_id integer DEFAULT 0,
    created_by integer DEFAULT 0,
    updated_by integer DEFAULT 0,
    status integer DEFAULT 1 NOT NULL,
    create_time timestamp without time zone,
    update_time timestamp without time zone,
    delete_time timestamp without time zone,
    is_show integer DEFAULT 1 NOT NULL,
    is_create integer DEFAULT 1 NOT NULL,
    is_update integer DEFAULT 1 NOT NULL,
    is_delete integer DEFAULT 1 NOT NULL
);


--
-- Name: sa_system_user_menu_id_seq; Type: SEQUENCE; Schema: public; Owner: -
--

ALTER TABLE public.sa_system_user_menu ALTER COLUMN id ADD GENERATED BY DEFAULT AS IDENTITY (
    SEQUENCE NAME public.sa_system_user_menu_id_seq
    START WITH 1
    INCREMENT BY 1
    NO MINVALUE
    NO MAXVALUE
    CACHE 1
);


--
-- Name: sa_system_user_post; Type: TABLE; Schema: public; Owner: -
--

CREATE TABLE public.sa_system_user_post (
    id integer NOT NULL,
    user_id integer NOT NULL,
    post_id integer NOT NULL,
    status integer DEFAULT 1 NOT NULL,
    created_by integer DEFAULT 0 NOT NULL,
    updated_by integer DEFAULT 0 NOT NULL,
    create_time timestamp without time zone,
    update_time timestamp without time zone,
    delete_time timestamp without time zone,
    tenant_id integer DEFAULT 0 NOT NULL
);


--
-- Name: sa_system_user_post_id_seq; Type: SEQUENCE; Schema: public; Owner: -
--

ALTER TABLE public.sa_system_user_post ALTER COLUMN id ADD GENERATED BY DEFAULT AS IDENTITY (
    SEQUENCE NAME public.sa_system_user_post_id_seq
    START WITH 1
    INCREMENT BY 1
    NO MINVALUE
    NO MAXVALUE
    CACHE 1
);


--
-- Name: sa_system_user_role; Type: TABLE; Schema: public; Owner: -
--

CREATE TABLE public.sa_system_user_role (
    id integer NOT NULL,
    user_id integer NOT NULL,
    role_id integer NOT NULL,
    status integer DEFAULT 1 NOT NULL,
    tenant_id integer DEFAULT 0 NOT NULL,
    created_by integer,
    updated_by integer,
    create_time timestamp without time zone,
    update_time timestamp without time zone,
    delete_time timestamp without time zone
);


--
-- Name: sa_system_user_role_id_seq; Type: SEQUENCE; Schema: public; Owner: -
--

ALTER TABLE public.sa_system_user_role ALTER COLUMN id ADD GENERATED BY DEFAULT AS IDENTITY (
    SEQUENCE NAME public.sa_system_user_role_id_seq
    START WITH 1
    INCREMENT BY 1
    NO MINVALUE
    NO MAXVALUE
    CACHE 1
);


--
-- Name: sa_system_user_tenant; Type: TABLE; Schema: public; Owner: -
--

CREATE TABLE public.sa_system_user_tenant (
    id integer NOT NULL,
    user_id integer NOT NULL,
    tenant_id integer NOT NULL,
    is_default integer DEFAULT 0 NOT NULL,
    join_time timestamp without time zone,
    is_super integer DEFAULT 0 NOT NULL,
    created_by integer DEFAULT 0 NOT NULL,
    updated_by integer DEFAULT 0 NOT NULL,
    create_time timestamp without time zone,
    update_time timestamp without time zone,
    delete_time timestamp without time zone,
    status integer DEFAULT 1 NOT NULL
);


--
-- Name: sa_system_user_tenant_id_seq; Type: SEQUENCE; Schema: public; Owner: -
--

ALTER TABLE public.sa_system_user_tenant ALTER COLUMN id ADD GENERATED BY DEFAULT AS IDENTITY (
    SEQUENCE NAME public.sa_system_user_tenant_id_seq
    START WITH 1
    INCREMENT BY 1
    NO MINVALUE
    NO MAXVALUE
    CACHE 1
);


--
-- Name: sec_agent_scans; Type: TABLE; Schema: public; Owner: -
--

CREATE TABLE public.sec_agent_scans (
    id bigint NOT NULL,
    agent_id character varying(128) NOT NULL,
    scan_id bigint NOT NULL,
    kind character varying(16) NOT NULL,
    score bigint DEFAULT 0 NOT NULL,
    payload_json text,
    create_time timestamp with time zone
);


--
-- Name: sec_agent_scans_id_seq; Type: SEQUENCE; Schema: public; Owner: -
--

CREATE SEQUENCE public.sec_agent_scans_id_seq
    START WITH 1
    INCREMENT BY 1
    NO MINVALUE
    NO MAXVALUE
    CACHE 1;


--
-- Name: sec_agent_scans_id_seq; Type: SEQUENCE OWNED BY; Schema: public; Owner: -
--

ALTER SEQUENCE public.sec_agent_scans_id_seq OWNED BY public.sec_agent_scans.id;


--
-- Name: sec_baseline_results; Type: TABLE; Schema: public; Owner: -
--

CREATE TABLE public.sec_baseline_results (
    id bigint NOT NULL,
    scan_id bigint NOT NULL,
    agent_id character varying(128) DEFAULT ''::character varying NOT NULL,
    category character varying(32) NOT NULL,
    item_key character varying(64) NOT NULL,
    title character varying(256) NOT NULL,
    status character varying(8) NOT NULL,
    detail character varying(1024) DEFAULT ''::character varying NOT NULL,
    suggestion character varying(1024) DEFAULT ''::character varying NOT NULL,
    weight bigint DEFAULT 1 NOT NULL,
    create_time timestamp with time zone
);


--
-- Name: sec_baseline_results_id_seq; Type: SEQUENCE; Schema: public; Owner: -
--

CREATE SEQUENCE public.sec_baseline_results_id_seq
    START WITH 1
    INCREMENT BY 1
    NO MINVALUE
    NO MAXVALUE
    CACHE 1;


--
-- Name: sec_baseline_results_id_seq; Type: SEQUENCE OWNED BY; Schema: public; Owner: -
--

ALTER SEQUENCE public.sec_baseline_results_id_seq OWNED BY public.sec_baseline_results.id;


--
-- Name: sec_fim_baselines; Type: TABLE; Schema: public; Owner: -
--

CREATE TABLE public.sec_fim_baselines (
    id bigint NOT NULL,
    path character varying(512) NOT NULL,
    sha256 character varying(64) NOT NULL,
    size bigint DEFAULT 0 NOT NULL,
    mod_time timestamp with time zone,
    enabled boolean DEFAULT true NOT NULL,
    update_time timestamp with time zone
);


--
-- Name: sec_fim_baselines_id_seq; Type: SEQUENCE; Schema: public; Owner: -
--

CREATE SEQUENCE public.sec_fim_baselines_id_seq
    START WITH 1
    INCREMENT BY 1
    NO MINVALUE
    NO MAXVALUE
    CACHE 1;


--
-- Name: sec_fim_baselines_id_seq; Type: SEQUENCE OWNED BY; Schema: public; Owner: -
--

ALTER SEQUENCE public.sec_fim_baselines_id_seq OWNED BY public.sec_fim_baselines.id;


--
-- Name: sec_fim_changes; Type: TABLE; Schema: public; Owner: -
--

CREATE TABLE public.sec_fim_changes (
    id bigint NOT NULL,
    agent_id character varying(128) DEFAULT ''::character varying NOT NULL,
    path character varying(512) NOT NULL,
    old_sha256 character varying(64) DEFAULT ''::character varying NOT NULL,
    new_sha256 character varying(64) DEFAULT ''::character varying NOT NULL,
    level character varying(16) NOT NULL,
    message character varying(512) NOT NULL,
    create_time timestamp with time zone
);


--
-- Name: sec_fim_changes_id_seq; Type: SEQUENCE; Schema: public; Owner: -
--

CREATE SEQUENCE public.sec_fim_changes_id_seq
    START WITH 1
    INCREMENT BY 1
    NO MINVALUE
    NO MAXVALUE
    CACHE 1;


--
-- Name: sec_fim_changes_id_seq; Type: SEQUENCE OWNED BY; Schema: public; Owner: -
--

ALTER SEQUENCE public.sec_fim_changes_id_seq OWNED BY public.sec_fim_changes.id;


--
-- Name: sec_threat_findings; Type: TABLE; Schema: public; Owner: -
--

CREATE TABLE public.sec_threat_findings (
    id bigint NOT NULL,
    agent_id character varying(128) DEFAULT ''::character varying NOT NULL,
    kind character varying(16) NOT NULL,
    name character varying(512) NOT NULL,
    detail character varying(1024) DEFAULT ''::character varying NOT NULL,
    severity character varying(16) NOT NULL,
    status character varying(16) DEFAULT 'active'::character varying NOT NULL,
    first_seen timestamp with time zone,
    last_seen timestamp with time zone,
    resolved_at timestamp with time zone
);


--
-- Name: sec_threat_findings_id_seq; Type: SEQUENCE; Schema: public; Owner: -
--

CREATE SEQUENCE public.sec_threat_findings_id_seq
    START WITH 1
    INCREMENT BY 1
    NO MINVALUE
    NO MAXVALUE
    CACHE 1;


--
-- Name: sec_threat_findings_id_seq; Type: SEQUENCE OWNED BY; Schema: public; Owner: -
--

ALTER SEQUENCE public.sec_threat_findings_id_seq OWNED BY public.sec_threat_findings.id;


--
-- Name: service_probe_states; Type: TABLE; Schema: public; Owner: -
--

CREATE TABLE public.service_probe_states (
    id bigint NOT NULL,
    agent_id character varying(128),
    target_id character varying(128),
    name character varying(255),
    state character varying(16),
    check_stage character varying(32),
    latency_ms bigint,
    last_checked_at timestamp with time zone,
    last_error text
);


--
-- Name: service_probe_states_id_seq; Type: SEQUENCE; Schema: public; Owner: -
--

CREATE SEQUENCE public.service_probe_states_id_seq
    START WITH 1
    INCREMENT BY 1
    NO MINVALUE
    NO MAXVALUE
    CACHE 1;


--
-- Name: service_probe_states_id_seq; Type: SEQUENCE OWNED BY; Schema: public; Owner: -
--

ALTER SEQUENCE public.service_probe_states_id_seq OWNED BY public.service_probe_states.id;


--
-- Name: ssh_commands; Type: TABLE; Schema: public; Owner: -
--

CREATE TABLE public.ssh_commands (
    id bigint NOT NULL,
    session_id bigint,
    seq bigint,
    command text,
    recorded_at timestamp with time zone
);


--
-- Name: ssh_commands_id_seq; Type: SEQUENCE; Schema: public; Owner: -
--

CREATE SEQUENCE public.ssh_commands_id_seq
    START WITH 1
    INCREMENT BY 1
    NO MINVALUE
    NO MAXVALUE
    CACHE 1;


--
-- Name: ssh_commands_id_seq; Type: SEQUENCE OWNED BY; Schema: public; Owner: -
--

ALTER SEQUENCE public.ssh_commands_id_seq OWNED BY public.ssh_commands.id;


--
-- Name: ssh_sessions; Type: TABLE; Schema: public; Owner: -
--

CREATE TABLE public.ssh_sessions (
    id bigint NOT NULL,
    agent_id character varying(128),
    operator character varying(128),
    username character varying(128),
    client_ip character varying(64),
    status character varying(16),
    close_reason character varying(255),
    recording_path character varying(512),
    bytes_in bigint,
    bytes_out bigint,
    started_at timestamp with time zone,
    ended_at timestamp with time zone
);


--
-- Name: ssh_sessions_id_seq; Type: SEQUENCE; Schema: public; Owner: -
--

CREATE SEQUENCE public.ssh_sessions_id_seq
    START WITH 1
    INCREMENT BY 1
    NO MINVALUE
    NO MAXVALUE
    CACHE 1;


--
-- Name: ssh_sessions_id_seq; Type: SEQUENCE OWNED BY; Schema: public; Owner: -
--

ALTER SEQUENCE public.ssh_sessions_id_seq OWNED BY public.ssh_sessions.id;


--
-- Name: t_history_record; Type: TABLE; Schema: public; Owner: -
--

CREATE TABLE public.t_history_record (
    id character varying(50) NOT NULL,
    source character varying(20) DEFAULT NULL::character varying,
    pattern character varying(20) DEFAULT NULL::character varying,
    name character varying(100) DEFAULT NULL::character varying,
    create_time timestamp without time zone
);


--
-- Name: t_memory_detail; Type: TABLE; Schema: public; Owner: -
--

CREATE TABLE public.t_memory_detail (
    id character varying(50) NOT NULL,
    source_id character varying(50) DEFAULT NULL::character varying,
    type character varying(10) DEFAULT NULL::character varying,
    content text,
    create_time timestamp without time zone
);


--
-- Name: t_system_model; Type: TABLE; Schema: public; Owner: -
--

CREATE TABLE public.t_system_model (
    id character varying(50) NOT NULL,
    model_name character varying(50) DEFAULT NULL::character varying,
    base_url character varying(100) DEFAULT NULL::character varying,
    api_key character varying(100) DEFAULT NULL::character varying,
    type character varying(20) DEFAULT NULL::character varying,
    source character varying(20) DEFAULT NULL::character varying,
    create_time timestamp without time zone
);


--
-- Name: t_system_setting; Type: TABLE; Schema: public; Owner: -
--

CREATE TABLE public.t_system_setting (
    id character varying(50) NOT NULL,
    source character varying(20) DEFAULT NULL::character varying,
    content json,
    create_time timestamp without time zone
);


--
-- Name: agent_ip_histories id; Type: DEFAULT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.agent_ip_histories ALTER COLUMN id SET DEFAULT nextval('public.agent_ip_histories_id_seq'::regclass);


--
-- Name: alert_channels id; Type: DEFAULT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.alert_channels ALTER COLUMN id SET DEFAULT nextval('public.alert_channels_id_seq'::regclass);


--
-- Name: alert_events id; Type: DEFAULT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.alert_events ALTER COLUMN id SET DEFAULT nextval('public.alert_events_id_seq'::regclass);


--
-- Name: alert_notifications id; Type: DEFAULT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.alert_notifications ALTER COLUMN id SET DEFAULT nextval('public.alert_notifications_id_seq'::regclass);


--
-- Name: alert_rules id; Type: DEFAULT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.alert_rules ALTER COLUMN id SET DEFAULT nextval('public.alert_rules_id_seq'::regclass);


--
-- Name: alerts id; Type: DEFAULT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.alerts ALTER COLUMN id SET DEFAULT nextval('public.alerts_id_seq'::regclass);


--
-- Name: audit_records id; Type: DEFAULT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.audit_records ALTER COLUMN id SET DEFAULT nextval('public.audit_records_id_seq'::regclass);


--
-- Name: batch_exec_items id; Type: DEFAULT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.batch_exec_items ALTER COLUMN id SET DEFAULT nextval('public.batch_exec_items_id_seq'::regclass);


--
-- Name: batch_exec_tasks id; Type: DEFAULT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.batch_exec_tasks ALTER COLUMN id SET DEFAULT nextval('public.batch_exec_tasks_id_seq'::regclass);


--
-- Name: batch_upload_items id; Type: DEFAULT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.batch_upload_items ALTER COLUMN id SET DEFAULT nextval('public.batch_upload_items_id_seq'::regclass);


--
-- Name: batch_upload_tasks id; Type: DEFAULT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.batch_upload_tasks ALTER COLUMN id SET DEFAULT nextval('public.batch_upload_tasks_id_seq'::regclass);


--
-- Name: change_ignore id; Type: DEFAULT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.change_ignore ALTER COLUMN id SET DEFAULT nextval('public.change_ignore_id_seq'::regclass);


--
-- Name: config_documents id; Type: DEFAULT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.config_documents ALTER COLUMN id SET DEFAULT nextval('public.config_documents_id_seq'::regclass);


--
-- Name: dangerous_commands id; Type: DEFAULT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.dangerous_commands ALTER COLUMN id SET DEFAULT nextval('public.dangerous_commands_id_seq'::regclass);


--
-- Name: docker_container_states id; Type: DEFAULT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.docker_container_states ALTER COLUMN id SET DEFAULT nextval('public.docker_container_states_id_seq'::regclass);


--
-- Name: ec_actions id; Type: DEFAULT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.ec_actions ALTER COLUMN id SET DEFAULT nextval('public.ec_actions_id_seq'::regclass);


--
-- Name: ec_blocks id; Type: DEFAULT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.ec_blocks ALTER COLUMN id SET DEFAULT nextval('public.ec_blocks_id_seq'::regclass);


--
-- Name: ec_feedbacks id; Type: DEFAULT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.ec_feedbacks ALTER COLUMN id SET DEFAULT nextval('public.ec_feedbacks_id_seq'::regclass);


--
-- Name: ec_policies id; Type: DEFAULT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.ec_policies ALTER COLUMN id SET DEFAULT nextval('public.ec_policies_id_seq'::regclass);


--
-- Name: ec_quarantines id; Type: DEFAULT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.ec_quarantines ALTER COLUMN id SET DEFAULT nextval('public.ec_quarantines_id_seq'::regclass);


--
-- Name: ec_runs id; Type: DEFAULT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.ec_runs ALTER COLUMN id SET DEFAULT nextval('public.ec_runs_id_seq'::regclass);


--
-- Name: ec_signal_queue id; Type: DEFAULT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.ec_signal_queue ALTER COLUMN id SET DEFAULT nextval('public.ec_signal_queue_id_seq'::regclass);


--
-- Name: maintenance_windows id; Type: DEFAULT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.maintenance_windows ALTER COLUMN id SET DEFAULT nextval('public.maintenance_windows_id_seq'::regclass);


--
-- Name: metric_receipts id; Type: DEFAULT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.metric_receipts ALTER COLUMN id SET DEFAULT nextval('public.metric_receipts_id_seq'::regclass);


--
-- Name: outbox_events id; Type: DEFAULT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.outbox_events ALTER COLUMN id SET DEFAULT nextval('public.outbox_events_id_seq'::regclass);


--
-- Name: rdp_sessions id; Type: DEFAULT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.rdp_sessions ALTER COLUMN id SET DEFAULT nextval('public.rdp_sessions_id_seq'::regclass);


--
-- Name: remote_endpoints id; Type: DEFAULT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.remote_endpoints ALTER COLUMN id SET DEFAULT nextval('public.remote_endpoints_id_seq'::regclass);


--
-- Name: sa_ai_chat_messages id; Type: DEFAULT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.sa_ai_chat_messages ALTER COLUMN id SET DEFAULT nextval('public.sa_ai_chat_messages_id_seq'::regclass);


--
-- Name: sa_ai_mcp_servers id; Type: DEFAULT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.sa_ai_mcp_servers ALTER COLUMN id SET DEFAULT nextval('public.sa_ai_mcp_servers_id_seq'::regclass);


--
-- Name: sa_ai_models id; Type: DEFAULT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.sa_ai_models ALTER COLUMN id SET DEFAULT nextval('public.sa_ai_models_id_seq'::regclass);


--
-- Name: sa_ai_providers id; Type: DEFAULT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.sa_ai_providers ALTER COLUMN id SET DEFAULT nextval('public.sa_ai_providers_id_seq'::regclass);


--
-- Name: sa_ai_reports id; Type: DEFAULT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.sa_ai_reports ALTER COLUMN id SET DEFAULT nextval('public.sa_ai_reports_id_seq'::regclass);


--
-- Name: sa_job id; Type: DEFAULT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.sa_job ALTER COLUMN id SET DEFAULT nextval('public.sa_job_id_seq'::regclass);


--
-- Name: sa_job job_id; Type: DEFAULT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.sa_job ALTER COLUMN job_id SET DEFAULT nextval('public.sa_job_job_id_seq'::regclass);


--
-- Name: sa_job_log id; Type: DEFAULT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.sa_job_log ALTER COLUMN id SET DEFAULT nextval('public.sa_job_log_id_seq'::regclass);


--
-- Name: sec_agent_scans id; Type: DEFAULT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.sec_agent_scans ALTER COLUMN id SET DEFAULT nextval('public.sec_agent_scans_id_seq'::regclass);


--
-- Name: sec_baseline_results id; Type: DEFAULT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.sec_baseline_results ALTER COLUMN id SET DEFAULT nextval('public.sec_baseline_results_id_seq'::regclass);


--
-- Name: sec_fim_baselines id; Type: DEFAULT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.sec_fim_baselines ALTER COLUMN id SET DEFAULT nextval('public.sec_fim_baselines_id_seq'::regclass);


--
-- Name: sec_fim_changes id; Type: DEFAULT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.sec_fim_changes ALTER COLUMN id SET DEFAULT nextval('public.sec_fim_changes_id_seq'::regclass);


--
-- Name: sec_threat_findings id; Type: DEFAULT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.sec_threat_findings ALTER COLUMN id SET DEFAULT nextval('public.sec_threat_findings_id_seq'::regclass);


--
-- Name: service_probe_states id; Type: DEFAULT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.service_probe_states ALTER COLUMN id SET DEFAULT nextval('public.service_probe_states_id_seq'::regclass);


--
-- Name: ssh_commands id; Type: DEFAULT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.ssh_commands ALTER COLUMN id SET DEFAULT nextval('public.ssh_commands_id_seq'::regclass);


--
-- Name: ssh_sessions id; Type: DEFAULT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.ssh_sessions ALTER COLUMN id SET DEFAULT nextval('public.ssh_sessions_id_seq'::regclass);


--
-- Name: agent_ip_histories agent_ip_histories_pkey_1; Type: CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.agent_ip_histories
    ADD CONSTRAINT agent_ip_histories_pkey_1 PRIMARY KEY (id);


--
-- Name: agents agents_pkey_1; Type: CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.agents
    ADD CONSTRAINT agents_pkey_1 PRIMARY KEY (id);


--
-- Name: alert_channels alert_channels_pkey; Type: CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.alert_channels
    ADD CONSTRAINT alert_channels_pkey PRIMARY KEY (id);


--
-- Name: alert_events alert_events_pkey_1; Type: CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.alert_events
    ADD CONSTRAINT alert_events_pkey_1 PRIMARY KEY (id);


--
-- Name: alert_notifications alert_notifications_pkey; Type: CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.alert_notifications
    ADD CONSTRAINT alert_notifications_pkey PRIMARY KEY (id);


--
-- Name: alert_rule_channels alert_rule_channels_pkey; Type: CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.alert_rule_channels
    ADD CONSTRAINT alert_rule_channels_pkey PRIMARY KEY (rule_id, channel_id);


--
-- Name: alert_rules alert_rules_pkey_1; Type: CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.alert_rules
    ADD CONSTRAINT alert_rules_pkey_1 PRIMARY KEY (id);


--
-- Name: alerts alerts_pkey_1; Type: CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.alerts
    ADD CONSTRAINT alerts_pkey_1 PRIMARY KEY (id);


--
-- Name: audit_records audit_records_pkey_1; Type: CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.audit_records
    ADD CONSTRAINT audit_records_pkey_1 PRIMARY KEY (id);


--
-- Name: batch_exec_items batch_exec_items_pkey; Type: CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.batch_exec_items
    ADD CONSTRAINT batch_exec_items_pkey PRIMARY KEY (id);


--
-- Name: batch_exec_tasks batch_exec_tasks_pkey; Type: CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.batch_exec_tasks
    ADD CONSTRAINT batch_exec_tasks_pkey PRIMARY KEY (id);


--
-- Name: batch_upload_items batch_upload_items_pkey; Type: CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.batch_upload_items
    ADD CONSTRAINT batch_upload_items_pkey PRIMARY KEY (id);


--
-- Name: batch_upload_tasks batch_upload_tasks_pkey; Type: CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.batch_upload_tasks
    ADD CONSTRAINT batch_upload_tasks_pkey PRIMARY KEY (id);


--
-- Name: change_chain_meta change_chain_meta_pkey; Type: CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.change_chain_meta
    ADD CONSTRAINT change_chain_meta_pkey PRIMARY KEY (agent_id);


--
-- Name: change_diffs change_diffs_pkey; Type: CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.change_diffs
    ADD CONSTRAINT change_diffs_pkey PRIMARY KEY (agent_id, change_id);


--
-- Name: change_events change_events_pkey; Type: CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.change_events
    ADD CONSTRAINT change_events_pkey PRIMARY KEY (id, agent_id);


--
-- Name: change_ignore change_ignore_pkey; Type: CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.change_ignore
    ADD CONSTRAINT change_ignore_pkey PRIMARY KEY (id);


--
-- Name: change_offsets change_offsets_pkey; Type: CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.change_offsets
    ADD CONSTRAINT change_offsets_pkey PRIMARY KEY (agent_id, source, path);


--
-- Name: change_reviews change_reviews_pkey; Type: CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.change_reviews
    ADD CONSTRAINT change_reviews_pkey PRIMARY KEY (agent_id, change_id);


--
-- Name: change_settings change_settings_pkey; Type: CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.change_settings
    ADD CONSTRAINT change_settings_pkey PRIMARY KEY (agent_id);


--
-- Name: change_snapshots change_snapshots_pkey; Type: CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.change_snapshots
    ADD CONSTRAINT change_snapshots_pkey PRIMARY KEY (agent_id, change_id);


--
-- Name: config_documents config_documents_pkey_1; Type: CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.config_documents
    ADD CONSTRAINT config_documents_pkey_1 PRIMARY KEY (id);


--
-- Name: dangerous_commands dangerous_commands_pkey_1; Type: CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.dangerous_commands
    ADD CONSTRAINT dangerous_commands_pkey_1 PRIMARY KEY (id);


--
-- Name: docker_container_states docker_container_states_pkey_1; Type: CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.docker_container_states
    ADD CONSTRAINT docker_container_states_pkey_1 PRIMARY KEY (id);


--
-- Name: ec_actions ec_actions_pkey; Type: CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.ec_actions
    ADD CONSTRAINT ec_actions_pkey PRIMARY KEY (id);


--
-- Name: ec_blocks ec_blocks_pkey; Type: CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.ec_blocks
    ADD CONSTRAINT ec_blocks_pkey PRIMARY KEY (id);


--
-- Name: ec_campaigns ec_campaigns_pkey; Type: CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.ec_campaigns
    ADD CONSTRAINT ec_campaigns_pkey PRIMARY KEY (id);


--
-- Name: ec_feedbacks ec_feedbacks_pkey; Type: CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.ec_feedbacks
    ADD CONSTRAINT ec_feedbacks_pkey PRIMARY KEY (id);


--
-- Name: ec_incidents ec_incidents_pkey; Type: CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.ec_incidents
    ADD CONSTRAINT ec_incidents_pkey PRIMARY KEY (id);


--
-- Name: ec_policies ec_policies_pkey; Type: CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.ec_policies
    ADD CONSTRAINT ec_policies_pkey PRIMARY KEY (id);


--
-- Name: ec_quarantines ec_quarantines_pkey; Type: CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.ec_quarantines
    ADD CONSTRAINT ec_quarantines_pkey PRIMARY KEY (id);


--
-- Name: ec_runs ec_runs_pkey; Type: CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.ec_runs
    ADD CONSTRAINT ec_runs_pkey PRIMARY KEY (id);


--
-- Name: ec_settings ec_settings_pkey; Type: CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.ec_settings
    ADD CONSTRAINT ec_settings_pkey PRIMARY KEY (key);


--
-- Name: ec_signal_queue ec_signal_queue_pkey; Type: CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.ec_signal_queue
    ADD CONSTRAINT ec_signal_queue_pkey PRIMARY KEY (id);


--
-- Name: ec_signals ec_signals_pkey; Type: CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.ec_signals
    ADD CONSTRAINT ec_signals_pkey PRIMARY KEY (id);


--
-- Name: maintenance_windows maintenance_windows_pkey_1; Type: CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.maintenance_windows
    ADD CONSTRAINT maintenance_windows_pkey_1 PRIMARY KEY (id);


--
-- Name: metric_receipts metric_receipts_pkey_1; Type: CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.metric_receipts
    ADD CONSTRAINT metric_receipts_pkey_1 PRIMARY KEY (id);


--
-- Name: outbox_events outbox_events_pkey_1; Type: CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.outbox_events
    ADD CONSTRAINT outbox_events_pkey_1 PRIMARY KEY (id);


--
-- Name: rdp_sessions rdp_sessions_pkey_1; Type: CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.rdp_sessions
    ADD CONSTRAINT rdp_sessions_pkey_1 PRIMARY KEY (id);


--
-- Name: remote_endpoints remote_endpoints_pkey_1; Type: CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.remote_endpoints
    ADD CONSTRAINT remote_endpoints_pkey_1 PRIMARY KEY (id);


--
-- Name: sa_ai_approvals sa_ai_approvals_pkey; Type: CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.sa_ai_approvals
    ADD CONSTRAINT sa_ai_approvals_pkey PRIMARY KEY (id);


--
-- Name: sa_ai_chat_messages sa_ai_chat_messages_pkey; Type: CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.sa_ai_chat_messages
    ADD CONSTRAINT sa_ai_chat_messages_pkey PRIMARY KEY (id);


--
-- Name: sa_ai_mcp_servers sa_ai_mcp_servers_pkey; Type: CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.sa_ai_mcp_servers
    ADD CONSTRAINT sa_ai_mcp_servers_pkey PRIMARY KEY (id);


--
-- Name: sa_ai_models sa_ai_models_pkey; Type: CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.sa_ai_models
    ADD CONSTRAINT sa_ai_models_pkey PRIMARY KEY (id);


--
-- Name: sa_ai_providers sa_ai_providers_pkey; Type: CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.sa_ai_providers
    ADD CONSTRAINT sa_ai_providers_pkey PRIMARY KEY (id);


--
-- Name: sa_ai_reports sa_ai_reports_pkey; Type: CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.sa_ai_reports
    ADD CONSTRAINT sa_ai_reports_pkey PRIMARY KEY (id);


--
-- Name: sa_ai_settings sa_ai_settings_pkey; Type: CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.sa_ai_settings
    ADD CONSTRAINT sa_ai_settings_pkey PRIMARY KEY (key);


--
-- Name: sa_job_log sa_job_log_pkey; Type: CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.sa_job_log
    ADD CONSTRAINT sa_job_log_pkey PRIMARY KEY (id);


--
-- Name: sa_job sa_job_pkey_1; Type: CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.sa_job
    ADD CONSTRAINT sa_job_pkey_1 PRIMARY KEY (id);


--
-- Name: sa_system_attachment sa_system_attachment_pkey; Type: CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.sa_system_attachment
    ADD CONSTRAINT sa_system_attachment_pkey PRIMARY KEY (id);


--
-- Name: sa_system_category sa_system_category_pkey; Type: CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.sa_system_category
    ADD CONSTRAINT sa_system_category_pkey PRIMARY KEY (id);


--
-- Name: sa_system_config_group sa_system_config_group_pkey; Type: CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.sa_system_config_group
    ADD CONSTRAINT sa_system_config_group_pkey PRIMARY KEY (id);


--
-- Name: sa_system_config sa_system_config_pkey; Type: CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.sa_system_config
    ADD CONSTRAINT sa_system_config_pkey PRIMARY KEY (id);


--
-- Name: sa_system_dept sa_system_dept_pkey; Type: CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.sa_system_dept
    ADD CONSTRAINT sa_system_dept_pkey PRIMARY KEY (id);


--
-- Name: sa_system_dict_data sa_system_dict_data_pkey; Type: CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.sa_system_dict_data
    ADD CONSTRAINT sa_system_dict_data_pkey PRIMARY KEY (id);


--
-- Name: sa_system_dict_type sa_system_dict_type_pkey; Type: CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.sa_system_dict_type
    ADD CONSTRAINT sa_system_dict_type_pkey PRIMARY KEY (id);


--
-- Name: sa_system_login_log sa_system_login_log_pkey; Type: CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.sa_system_login_log
    ADD CONSTRAINT sa_system_login_log_pkey PRIMARY KEY (id);


--
-- Name: sa_system_menu sa_system_menu_pkey; Type: CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.sa_system_menu
    ADD CONSTRAINT sa_system_menu_pkey PRIMARY KEY (id);


--
-- Name: sa_system_meta sa_system_meta_pkey; Type: CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.sa_system_meta
    ADD CONSTRAINT sa_system_meta_pkey PRIMARY KEY (key);


--
-- Name: sa_system_notice sa_system_notice_pkey; Type: CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.sa_system_notice
    ADD CONSTRAINT sa_system_notice_pkey PRIMARY KEY (id);


--
-- Name: sa_system_notice_read sa_system_notice_read_pkey; Type: CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.sa_system_notice_read
    ADD CONSTRAINT sa_system_notice_read_pkey PRIMARY KEY (id);


--
-- Name: sa_system_oper_log sa_system_oper_log_pkey; Type: CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.sa_system_oper_log
    ADD CONSTRAINT sa_system_oper_log_pkey PRIMARY KEY (id);


--
-- Name: sa_system_post sa_system_post_pkey; Type: CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.sa_system_post
    ADD CONSTRAINT sa_system_post_pkey PRIMARY KEY (id);


--
-- Name: sa_system_refresh_token sa_system_refresh_token_pkey; Type: CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.sa_system_refresh_token
    ADD CONSTRAINT sa_system_refresh_token_pkey PRIMARY KEY (id);


--
-- Name: sa_system_role_dept sa_system_role_dept_pkey; Type: CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.sa_system_role_dept
    ADD CONSTRAINT sa_system_role_dept_pkey PRIMARY KEY (id);


--
-- Name: sa_system_role_menu sa_system_role_menu_pkey; Type: CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.sa_system_role_menu
    ADD CONSTRAINT sa_system_role_menu_pkey PRIMARY KEY (id);


--
-- Name: sa_system_role sa_system_role_pkey; Type: CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.sa_system_role
    ADD CONSTRAINT sa_system_role_pkey PRIMARY KEY (id);


--
-- Name: sa_system_tenant sa_system_tenant_pkey; Type: CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.sa_system_tenant
    ADD CONSTRAINT sa_system_tenant_pkey PRIMARY KEY (id);


--
-- Name: sa_system_user_dept sa_system_user_dept_pkey; Type: CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.sa_system_user_dept
    ADD CONSTRAINT sa_system_user_dept_pkey PRIMARY KEY (id);


--
-- Name: sa_system_user_menu sa_system_user_menu_pkey; Type: CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.sa_system_user_menu
    ADD CONSTRAINT sa_system_user_menu_pkey PRIMARY KEY (id);


--
-- Name: sa_system_user sa_system_user_pkey; Type: CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.sa_system_user
    ADD CONSTRAINT sa_system_user_pkey PRIMARY KEY (id);


--
-- Name: sa_system_user_post sa_system_user_post_pkey; Type: CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.sa_system_user_post
    ADD CONSTRAINT sa_system_user_post_pkey PRIMARY KEY (id);


--
-- Name: sa_system_user_role sa_system_user_role_pkey; Type: CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.sa_system_user_role
    ADD CONSTRAINT sa_system_user_role_pkey PRIMARY KEY (id);


--
-- Name: sa_system_user_tenant sa_system_user_tenant_pkey; Type: CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.sa_system_user_tenant
    ADD CONSTRAINT sa_system_user_tenant_pkey PRIMARY KEY (id);


--
-- Name: sec_agent_scans sec_agent_scans_pkey; Type: CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.sec_agent_scans
    ADD CONSTRAINT sec_agent_scans_pkey PRIMARY KEY (id);


--
-- Name: sec_baseline_results sec_baseline_results_pkey; Type: CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.sec_baseline_results
    ADD CONSTRAINT sec_baseline_results_pkey PRIMARY KEY (id);


--
-- Name: sec_fim_baselines sec_fim_baselines_pkey; Type: CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.sec_fim_baselines
    ADD CONSTRAINT sec_fim_baselines_pkey PRIMARY KEY (id);


--
-- Name: sec_fim_changes sec_fim_changes_pkey; Type: CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.sec_fim_changes
    ADD CONSTRAINT sec_fim_changes_pkey PRIMARY KEY (id);


--
-- Name: sec_threat_findings sec_threat_findings_pkey; Type: CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.sec_threat_findings
    ADD CONSTRAINT sec_threat_findings_pkey PRIMARY KEY (id);


--
-- Name: t_history_record t_history_record_pkey; Type: CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.t_history_record
    ADD CONSTRAINT t_history_record_pkey PRIMARY KEY (id);


--
-- Name: t_memory_detail t_memory_detail_pkey; Type: CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.t_memory_detail
    ADD CONSTRAINT t_memory_detail_pkey PRIMARY KEY (id);


--
-- Name: t_system_model t_system_model_pkey; Type: CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.t_system_model
    ADD CONSTRAINT t_system_model_pkey PRIMARY KEY (id);


--
-- Name: t_system_setting t_system_setting_pkey; Type: CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.t_system_setting
    ADD CONSTRAINT t_system_setting_pkey PRIMARY KEY (id);


--
-- Name: idx_agent_ip_histories_agent_id; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX idx_agent_ip_histories_agent_id ON public.agent_ip_histories USING btree (agent_id);


--
-- Name: idx_agent_ip_histories_agent_id_1; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX idx_agent_ip_histories_agent_id_1 ON public.agent_ip_histories USING btree (agent_id);


--
-- Name: idx_agent_ip_histories_ip_address; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX idx_agent_ip_histories_ip_address ON public.agent_ip_histories USING btree (ip_address);


--
-- Name: idx_agent_ip_histories_ip_address_1; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX idx_agent_ip_histories_ip_address_1 ON public.agent_ip_histories USING btree (ip_address);


--
-- Name: idx_agents_boot_id; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX idx_agents_boot_id ON public.agents USING btree (boot_id);


--
-- Name: idx_agents_boot_id_1; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX idx_agents_boot_id_1 ON public.agents USING btree (boot_id);


--
-- Name: idx_agents_environment; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX idx_agents_environment ON public.agents USING btree (environment);


--
-- Name: idx_agents_environment_1; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX idx_agents_environment_1 ON public.agents USING btree (environment);


--
-- Name: idx_agents_last_heartbeat_at; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX idx_agents_last_heartbeat_at ON public.agents USING btree (last_heartbeat_at);


--
-- Name: idx_agents_last_heartbeat_at_1; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX idx_agents_last_heartbeat_at_1 ON public.agents USING btree (last_heartbeat_at);


--
-- Name: idx_agents_last_metric_at; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX idx_agents_last_metric_at ON public.agents USING btree (last_metric_at);


--
-- Name: idx_agents_last_metric_at_1; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX idx_agents_last_metric_at_1 ON public.agents USING btree (last_metric_at);


--
-- Name: idx_agents_last_telegraf_metric; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX idx_agents_last_telegraf_metric ON public.agents USING btree (last_telegraf_metric);


--
-- Name: idx_agents_last_telegraf_metric_1; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX idx_agents_last_telegraf_metric_1 ON public.agents USING btree (last_telegraf_metric);


--
-- Name: idx_agents_online_state; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX idx_agents_online_state ON public.agents USING btree (online_state);


--
-- Name: idx_agents_online_state_1; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX idx_agents_online_state_1 ON public.agents USING btree (online_state);


--
-- Name: idx_agents_role; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX idx_agents_role ON public.agents USING btree (role);


--
-- Name: idx_agents_role_1; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX idx_agents_role_1 ON public.agents USING btree (role);


--
-- Name: idx_agents_site; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX idx_agents_site ON public.agents USING btree (site);


--
-- Name: idx_agents_site_1; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX idx_agents_site_1 ON public.agents USING btree (site);


--
-- Name: idx_agents_telegraf_state; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX idx_agents_telegraf_state ON public.agents USING btree (telegraf_state);


--
-- Name: idx_agents_telegraf_state_1; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX idx_agents_telegraf_state_1 ON public.agents USING btree (telegraf_state);


--
-- Name: idx_alert_channels_type; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX idx_alert_channels_type ON public.alert_channels USING btree (type);


--
-- Name: idx_alert_events_agent_id; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX idx_alert_events_agent_id ON public.alert_events USING btree (agent_id);


--
-- Name: idx_alert_events_agent_id_1; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX idx_alert_events_agent_id_1 ON public.alert_events USING btree (agent_id);


--
-- Name: idx_alert_events_alert_id; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX idx_alert_events_alert_id ON public.alert_events USING btree (alert_id);


--
-- Name: idx_alert_events_alert_id_1; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX idx_alert_events_alert_id_1 ON public.alert_events USING btree (alert_id);


--
-- Name: idx_alert_events_created_at; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX idx_alert_events_created_at ON public.alert_events USING btree (created_at);


--
-- Name: idx_alert_events_created_at_1; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX idx_alert_events_created_at_1 ON public.alert_events USING btree (created_at);


--
-- Name: idx_alert_events_metric_key; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX idx_alert_events_metric_key ON public.alert_events USING btree (metric_key);


--
-- Name: idx_alert_events_metric_key_1; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX idx_alert_events_metric_key_1 ON public.alert_events USING btree (metric_key);


--
-- Name: idx_alert_notifications_alert_id; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX idx_alert_notifications_alert_id ON public.alert_notifications USING btree (alert_id);


--
-- Name: idx_alert_notifications_channel_id; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX idx_alert_notifications_channel_id ON public.alert_notifications USING btree (channel_id);


--
-- Name: idx_alert_notifications_created_at; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX idx_alert_notifications_created_at ON public.alert_notifications USING btree (created_at);


--
-- Name: idx_alert_notifications_rule_id; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX idx_alert_notifications_rule_id ON public.alert_notifications USING btree (rule_id);


--
-- Name: idx_alert_notifications_status; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX idx_alert_notifications_status ON public.alert_notifications USING btree (status);


--
-- Name: idx_alert_rules_enabled; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX idx_alert_rules_enabled ON public.alert_rules USING btree (enabled);


--
-- Name: idx_alert_rules_enabled_1; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX idx_alert_rules_enabled_1 ON public.alert_rules USING btree (enabled);


--
-- Name: idx_alert_rules_metric; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX idx_alert_rules_metric ON public.alert_rules USING btree (metric);


--
-- Name: idx_alert_rules_metric_1; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX idx_alert_rules_metric_1 ON public.alert_rules USING btree (metric);


--
-- Name: idx_alert_rules_metric_key; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX idx_alert_rules_metric_key ON public.alert_rules USING btree (metric_key);


--
-- Name: idx_alert_rules_metric_key_1; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX idx_alert_rules_metric_key_1 ON public.alert_rules USING btree (metric_key);


--
-- Name: idx_alert_rules_scope; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX idx_alert_rules_scope ON public.alert_rules USING btree (scope);


--
-- Name: idx_alert_rules_scope_1; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX idx_alert_rules_scope_1 ON public.alert_rules USING btree (scope);


--
-- Name: idx_alert_rules_target; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX idx_alert_rules_target ON public.alert_rules USING btree (target);


--
-- Name: idx_alert_rules_target_1; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX idx_alert_rules_target_1 ON public.alert_rules USING btree (target);


--
-- Name: idx_alerts_agent_id; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX idx_alerts_agent_id ON public.alerts USING btree (agent_id);


--
-- Name: idx_alerts_agent_id_1; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX idx_alerts_agent_id_1 ON public.alerts USING btree (agent_id);


--
-- Name: idx_alerts_closed_at; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX idx_alerts_closed_at ON public.alerts USING btree (closed_at);


--
-- Name: idx_alerts_closed_at_1; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX idx_alerts_closed_at_1 ON public.alerts USING btree (closed_at);


--
-- Name: idx_alerts_dedup_key; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX idx_alerts_dedup_key ON public.alerts USING btree (dedup_key);


--
-- Name: idx_alerts_dedup_key_1; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX idx_alerts_dedup_key_1 ON public.alerts USING btree (dedup_key);


--
-- Name: idx_alerts_metric_key; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX idx_alerts_metric_key ON public.alerts USING btree (metric_key);


--
-- Name: idx_alerts_metric_key_1; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX idx_alerts_metric_key_1 ON public.alerts USING btree (metric_key);


--
-- Name: idx_alerts_rule_id; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX idx_alerts_rule_id ON public.alerts USING btree (rule_id);


--
-- Name: idx_alerts_rule_id_1; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX idx_alerts_rule_id_1 ON public.alerts USING btree (rule_id);


--
-- Name: idx_alerts_state; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX idx_alerts_state ON public.alerts USING btree (state);


--
-- Name: idx_alerts_state_1; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX idx_alerts_state_1 ON public.alerts USING btree (state);


--
-- Name: idx_alerts_target_id; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX idx_alerts_target_id ON public.alerts USING btree (target_id);


--
-- Name: idx_alerts_target_id_1; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX idx_alerts_target_id_1 ON public.alerts USING btree (target_id);


--
-- Name: idx_audit_records_action; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX idx_audit_records_action ON public.audit_records USING btree (action);


--
-- Name: idx_audit_records_action_1; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX idx_audit_records_action_1 ON public.audit_records USING btree (action);


--
-- Name: idx_audit_records_actor; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX idx_audit_records_actor ON public.audit_records USING btree (actor);


--
-- Name: idx_audit_records_actor_1; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX idx_audit_records_actor_1 ON public.audit_records USING btree (actor);


--
-- Name: idx_audit_records_created_at; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX idx_audit_records_created_at ON public.audit_records USING btree (created_at);


--
-- Name: idx_audit_records_created_at_1; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX idx_audit_records_created_at_1 ON public.audit_records USING btree (created_at);


--
-- Name: idx_audit_records_resource; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX idx_audit_records_resource ON public.audit_records USING btree (resource);


--
-- Name: idx_audit_records_resource_1; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX idx_audit_records_resource_1 ON public.audit_records USING btree (resource);


--
-- Name: idx_batch_exec_items_agent_id; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX idx_batch_exec_items_agent_id ON public.batch_exec_items USING btree (agent_id);


--
-- Name: idx_batch_exec_items_task_id; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX idx_batch_exec_items_task_id ON public.batch_exec_items USING btree (task_id);


--
-- Name: idx_batch_exec_tasks_operator; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX idx_batch_exec_tasks_operator ON public.batch_exec_tasks USING btree (operator);


--
-- Name: idx_batch_exec_tasks_os; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX idx_batch_exec_tasks_os ON public.batch_exec_tasks USING btree (os);


--
-- Name: idx_batch_exec_tasks_started_at; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX idx_batch_exec_tasks_started_at ON public.batch_exec_tasks USING btree (started_at);


--
-- Name: idx_batch_exec_tasks_status; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX idx_batch_exec_tasks_status ON public.batch_exec_tasks USING btree (status);


--
-- Name: idx_batch_upload_items_agent_id; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX idx_batch_upload_items_agent_id ON public.batch_upload_items USING btree (agent_id);


--
-- Name: idx_batch_upload_items_task_id; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX idx_batch_upload_items_task_id ON public.batch_upload_items USING btree (task_id);


--
-- Name: idx_batch_upload_tasks_operator; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX idx_batch_upload_tasks_operator ON public.batch_upload_tasks USING btree (operator);


--
-- Name: idx_batch_upload_tasks_os; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX idx_batch_upload_tasks_os ON public.batch_upload_tasks USING btree (os);


--
-- Name: idx_batch_upload_tasks_started_at; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX idx_batch_upload_tasks_started_at ON public.batch_upload_tasks USING btree (started_at);


--
-- Name: idx_batch_upload_tasks_status; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX idx_batch_upload_tasks_status ON public.batch_upload_tasks USING btree (status);


--
-- Name: idx_change_ignore_agent_id; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX idx_change_ignore_agent_id ON public.change_ignore USING btree (agent_id);


--
-- Name: idx_change_reviews_verdict; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX idx_change_reviews_verdict ON public.change_reviews USING btree (verdict);


--
-- Name: idx_chg_ev_kind; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX idx_chg_ev_kind ON public.change_events USING btree (agent_id, kind);


--
-- Name: idx_chg_ev_object; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX idx_chg_ev_object ON public.change_events USING btree (agent_id, object_key);


--
-- Name: idx_chg_ev_time; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX idx_chg_ev_time ON public.change_events USING btree (agent_id, observed_at);


--
-- Name: idx_config_documents_active; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX idx_config_documents_active ON public.config_documents USING btree (active);


--
-- Name: idx_config_documents_active_1; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX idx_config_documents_active_1 ON public.config_documents USING btree (active);


--
-- Name: idx_config_documents_agent_id; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX idx_config_documents_agent_id ON public.config_documents USING btree (agent_id);


--
-- Name: idx_config_documents_agent_id_1; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX idx_config_documents_agent_id_1 ON public.config_documents USING btree (agent_id);


--
-- Name: idx_config_documents_version; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX idx_config_documents_version ON public.config_documents USING btree (version);


--
-- Name: idx_config_documents_version_1; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX idx_config_documents_version_1 ON public.config_documents USING btree (version);


--
-- Name: idx_docker_container_states_agent_id; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX idx_docker_container_states_agent_id ON public.docker_container_states USING btree (agent_id);


--
-- Name: idx_docker_container_states_agent_id_1; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX idx_docker_container_states_agent_id_1 ON public.docker_container_states USING btree (agent_id);


--
-- Name: idx_docker_container_states_container_id; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX idx_docker_container_states_container_id ON public.docker_container_states USING btree (container_id);


--
-- Name: idx_docker_container_states_container_id_1; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX idx_docker_container_states_container_id_1 ON public.docker_container_states USING btree (container_id);


--
-- Name: idx_docker_container_states_last_seen_at; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX idx_docker_container_states_last_seen_at ON public.docker_container_states USING btree (last_seen_at);


--
-- Name: idx_docker_container_states_last_seen_at_1; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX idx_docker_container_states_last_seen_at_1 ON public.docker_container_states USING btree (last_seen_at);


--
-- Name: idx_docker_container_states_state; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX idx_docker_container_states_state ON public.docker_container_states USING btree (state);


--
-- Name: idx_docker_container_states_state_1; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX idx_docker_container_states_state_1 ON public.docker_container_states USING btree (state);


--
-- Name: idx_ec_actions_agent_id; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX idx_ec_actions_agent_id ON public.ec_actions USING btree (agent_id);


--
-- Name: idx_ec_actions_incident_id; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX idx_ec_actions_incident_id ON public.ec_actions USING btree (incident_id);


--
-- Name: idx_ec_actions_session_id; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX idx_ec_actions_session_id ON public.ec_actions USING btree (session_id);


--
-- Name: idx_ec_actions_tool; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX idx_ec_actions_tool ON public.ec_actions USING btree (tool);


--
-- Name: idx_ec_actions_verdict; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX idx_ec_actions_verdict ON public.ec_actions USING btree (verdict);


--
-- Name: idx_ec_blocks_agent_id; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX idx_ec_blocks_agent_id ON public.ec_blocks USING btree (agent_id);


--
-- Name: idx_ec_blocks_expires_at; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX idx_ec_blocks_expires_at ON public.ec_blocks USING btree (expires_at);


--
-- Name: idx_ec_blocks_incident_id; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX idx_ec_blocks_incident_id ON public.ec_blocks USING btree (incident_id);


--
-- Name: idx_ec_blocks_ip; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX idx_ec_blocks_ip ON public.ec_blocks USING btree (ip);


--
-- Name: idx_ec_campaigns_agent_id; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX idx_ec_campaigns_agent_id ON public.ec_campaigns USING btree (agent_id);


--
-- Name: idx_ec_campaigns_last_seen; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX idx_ec_campaigns_last_seen ON public.ec_campaigns USING btree (last_seen);


--
-- Name: idx_ec_campaigns_severity; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX idx_ec_campaigns_severity ON public.ec_campaigns USING btree (severity);


--
-- Name: idx_ec_campaigns_status; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX idx_ec_campaigns_status ON public.ec_campaigns USING btree (status);


--
-- Name: idx_ec_feedbacks_fingerprint; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX idx_ec_feedbacks_fingerprint ON public.ec_feedbacks USING btree (fingerprint);


--
-- Name: idx_ec_feedbacks_signal_id; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX idx_ec_feedbacks_signal_id ON public.ec_feedbacks USING btree (signal_id);


--
-- Name: idx_ec_incidents_agent_id; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX idx_ec_incidents_agent_id ON public.ec_incidents USING btree (agent_id);


--
-- Name: idx_ec_incidents_approval_id; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX idx_ec_incidents_approval_id ON public.ec_incidents USING btree (approval_id);


--
-- Name: idx_ec_incidents_campaign_id; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX idx_ec_incidents_campaign_id ON public.ec_incidents USING btree (campaign_id);


--
-- Name: idx_ec_incidents_family; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX idx_ec_incidents_family ON public.ec_incidents USING btree (family);


--
-- Name: idx_ec_incidents_group_key; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX idx_ec_incidents_group_key ON public.ec_incidents USING btree (group_key);


--
-- Name: idx_ec_incidents_severity; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX idx_ec_incidents_severity ON public.ec_incidents USING btree (severity);


--
-- Name: idx_ec_incidents_status; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX idx_ec_incidents_status ON public.ec_incidents USING btree (status);


--
-- Name: idx_ec_policies_name; Type: INDEX; Schema: public; Owner: -
--

CREATE UNIQUE INDEX idx_ec_policies_name ON public.ec_policies USING btree (name);


--
-- Name: idx_ec_quarantines_agent_id; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX idx_ec_quarantines_agent_id ON public.ec_quarantines USING btree (agent_id);


--
-- Name: idx_ec_quarantines_incident_id; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX idx_ec_quarantines_incident_id ON public.ec_quarantines USING btree (incident_id);


--
-- Name: idx_ec_runs_incident_id; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX idx_ec_runs_incident_id ON public.ec_runs USING btree (incident_id);


--
-- Name: idx_ec_signal_queue_agent_id; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX idx_ec_signal_queue_agent_id ON public.ec_signal_queue USING btree (agent_id);


--
-- Name: idx_ec_signal_queue_created_at; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX idx_ec_signal_queue_created_at ON public.ec_signal_queue USING btree (create_time);


--
-- Name: idx_ec_signal_queue_observed_at; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX idx_ec_signal_queue_observed_at ON public.ec_signal_queue USING btree (observed_at);


--
-- Name: idx_ec_signals_agent_id; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX idx_ec_signals_agent_id ON public.ec_signals USING btree (agent_id);


--
-- Name: idx_ec_signals_dedup_key; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX idx_ec_signals_dedup_key ON public.ec_signals USING btree (dedup_key);


--
-- Name: idx_ec_signals_family; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX idx_ec_signals_family ON public.ec_signals USING btree (family);


--
-- Name: idx_ec_signals_fingerprint; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX idx_ec_signals_fingerprint ON public.ec_signals USING btree (fingerprint);


--
-- Name: idx_ec_signals_incident_id; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX idx_ec_signals_incident_id ON public.ec_signals USING btree (incident_id);


--
-- Name: idx_ec_signals_kind; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX idx_ec_signals_kind ON public.ec_signals USING btree (kind);


--
-- Name: idx_ec_signals_severity; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX idx_ec_signals_severity ON public.ec_signals USING btree (severity);


--
-- Name: idx_ec_signals_subject; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX idx_ec_signals_subject ON public.ec_signals USING btree (subject);


--
-- Name: idx_maintenance_windows_agent_id; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX idx_maintenance_windows_agent_id ON public.maintenance_windows USING btree (agent_id);


--
-- Name: idx_maintenance_windows_agent_id_1; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX idx_maintenance_windows_agent_id_1 ON public.maintenance_windows USING btree (agent_id);


--
-- Name: idx_maintenance_windows_ends_at; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX idx_maintenance_windows_ends_at ON public.maintenance_windows USING btree (ends_at);


--
-- Name: idx_maintenance_windows_ends_at_1; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX idx_maintenance_windows_ends_at_1 ON public.maintenance_windows USING btree (ends_at);


--
-- Name: idx_maintenance_windows_starts_at; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX idx_maintenance_windows_starts_at ON public.maintenance_windows USING btree (starts_at);


--
-- Name: idx_maintenance_windows_starts_at_1; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX idx_maintenance_windows_starts_at_1 ON public.maintenance_windows USING btree (starts_at);


--
-- Name: idx_maintenance_windows_target_id; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX idx_maintenance_windows_target_id ON public.maintenance_windows USING btree (target_id);


--
-- Name: idx_maintenance_windows_target_id_1; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX idx_maintenance_windows_target_id_1 ON public.maintenance_windows USING btree (target_id);


--
-- Name: idx_metric_receipt; Type: INDEX; Schema: public; Owner: -
--

CREATE UNIQUE INDEX idx_metric_receipt ON public.metric_receipts USING btree (agent_id, sequence);


--
-- Name: idx_metric_receipt_1; Type: INDEX; Schema: public; Owner: -
--

CREATE UNIQUE INDEX idx_metric_receipt_1 ON public.metric_receipts USING btree (agent_id, sequence);


--
-- Name: idx_outbox_events_available_at; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX idx_outbox_events_available_at ON public.outbox_events USING btree (available_at);


--
-- Name: idx_outbox_events_available_at_1; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX idx_outbox_events_available_at_1 ON public.outbox_events USING btree (available_at);


--
-- Name: idx_outbox_events_created_at; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX idx_outbox_events_created_at ON public.outbox_events USING btree (created_at);


--
-- Name: idx_outbox_events_created_at_1; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX idx_outbox_events_created_at_1 ON public.outbox_events USING btree (created_at);


--
-- Name: idx_outbox_events_key; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX idx_outbox_events_key ON public.outbox_events USING btree (key);


--
-- Name: idx_outbox_events_key_1; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX idx_outbox_events_key_1 ON public.outbox_events USING btree (key);


--
-- Name: idx_outbox_events_topic; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX idx_outbox_events_topic ON public.outbox_events USING btree (topic);


--
-- Name: idx_outbox_events_topic_1; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX idx_outbox_events_topic_1 ON public.outbox_events USING btree (topic);


--
-- Name: idx_sa_ai_approvals_run_id; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX idx_sa_ai_approvals_run_id ON public.sa_ai_approvals USING btree (run_id);


--
-- Name: idx_sa_ai_approvals_status; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX idx_sa_ai_approvals_status ON public.sa_ai_approvals USING btree (status);


--
-- Name: idx_sa_ai_chat_messages_agent_id; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX idx_sa_ai_chat_messages_agent_id ON public.sa_ai_chat_messages USING btree (agent_id);


--
-- Name: idx_sa_ai_chat_messages_run_id; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX idx_sa_ai_chat_messages_run_id ON public.sa_ai_chat_messages USING btree (run_id);


--
-- Name: idx_sa_ai_chat_messages_session_key; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX idx_sa_ai_chat_messages_session_key ON public.sa_ai_chat_messages USING btree (session_key);


--
-- Name: idx_sa_ai_mcp_servers_name; Type: INDEX; Schema: public; Owner: -
--

CREATE UNIQUE INDEX idx_sa_ai_mcp_servers_name ON public.sa_ai_mcp_servers USING btree (name);


--
-- Name: idx_sa_ai_reports_alert_id; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX idx_sa_ai_reports_alert_id ON public.sa_ai_reports USING btree (alert_id);


--
-- Name: idx_sa_ai_reports_created_at; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX idx_sa_ai_reports_created_at ON public.sa_ai_reports USING btree (create_time);


--
-- Name: idx_sec_agent_scans_agent_id; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX idx_sec_agent_scans_agent_id ON public.sec_agent_scans USING btree (agent_id);


--
-- Name: idx_sec_agent_scans_created_at; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX idx_sec_agent_scans_created_at ON public.sec_agent_scans USING btree (create_time);


--
-- Name: idx_sec_baseline_results_agent_id; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX idx_sec_baseline_results_agent_id ON public.sec_baseline_results USING btree (agent_id);


--
-- Name: idx_sec_baseline_results_scan_id; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX idx_sec_baseline_results_scan_id ON public.sec_baseline_results USING btree (scan_id);


--
-- Name: idx_sec_fim_baselines_path; Type: INDEX; Schema: public; Owner: -
--

CREATE UNIQUE INDEX idx_sec_fim_baselines_path ON public.sec_fim_baselines USING btree (path);


--
-- Name: idx_sec_fim_changes_agent_id; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX idx_sec_fim_changes_agent_id ON public.sec_fim_changes USING btree (agent_id);


--
-- Name: idx_sec_fim_changes_created_at; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX idx_sec_fim_changes_created_at ON public.sec_fim_changes USING btree (create_time);


--
-- Name: idx_sec_threat_findings_agent_id; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX idx_sec_threat_findings_agent_id ON public.sec_threat_findings USING btree (agent_id);


--
-- Name: idx_sec_threat_findings_status; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX idx_sec_threat_findings_status ON public.sec_threat_findings USING btree (status);


--
-- Name: idx_service_probe_states_agent_id; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX idx_service_probe_states_agent_id ON public.service_probe_states USING btree (agent_id);


--
-- Name: idx_service_probe_states_last_checked_at; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX idx_service_probe_states_last_checked_at ON public.service_probe_states USING btree (last_checked_at);


--
-- Name: idx_service_probe_states_state; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX idx_service_probe_states_state ON public.service_probe_states USING btree (state);


--
-- Name: idx_service_probe_states_target_id; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX idx_service_probe_states_target_id ON public.service_probe_states USING btree (target_id);


--
-- Name: idx_ssh_commands_session_id; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX idx_ssh_commands_session_id ON public.ssh_commands USING btree (session_id);


--
-- Name: ix_sa_system_attachment_category_id; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX ix_sa_system_attachment_category_id ON public.sa_system_attachment USING btree (category_id);


--
-- Name: ix_sa_system_attachment_delete_time; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX ix_sa_system_attachment_delete_time ON public.sa_system_attachment USING btree (delete_time);


--
-- Name: ix_sa_system_category_parent_id; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX ix_sa_system_category_parent_id ON public.sa_system_category USING btree (parent_id);


--
-- Name: ix_sa_system_dept_delete_time; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX ix_sa_system_dept_delete_time ON public.sa_system_dept USING btree (delete_time);


--
-- Name: ix_sa_system_dept_parent_id; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX ix_sa_system_dept_parent_id ON public.sa_system_dept USING btree (parent_id);


--
-- Name: ix_sa_system_dict_data_code; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX ix_sa_system_dict_data_code ON public.sa_system_dict_data USING btree (code);


--
-- Name: ix_sa_system_login_log_login_time; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX ix_sa_system_login_log_login_time ON public.sa_system_login_log USING btree (login_time);


--
-- Name: ix_sa_system_menu_delete_time; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX ix_sa_system_menu_delete_time ON public.sa_system_menu USING btree (delete_time);


--
-- Name: ix_sa_system_menu_parent_id; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX ix_sa_system_menu_parent_id ON public.sa_system_menu USING btree (parent_id);


--
-- Name: ix_sa_system_oper_log_create_time; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX ix_sa_system_oper_log_create_time ON public.sa_system_oper_log USING btree (create_time);


--
-- Name: ix_sa_system_oper_log_username; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX ix_sa_system_oper_log_username ON public.sa_system_oper_log USING btree (username);


--
-- Name: ix_sa_system_post_delete_time; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX ix_sa_system_post_delete_time ON public.sa_system_post USING btree (delete_time);


--
-- Name: ix_sa_system_refresh_token_expires_at; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX ix_sa_system_refresh_token_expires_at ON public.sa_system_refresh_token USING btree (expires_at);


--
-- Name: ix_sa_system_refresh_token_revoked_at; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX ix_sa_system_refresh_token_revoked_at ON public.sa_system_refresh_token USING btree (revoked_at);


--
-- Name: ix_sa_system_refresh_token_user_id; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX ix_sa_system_refresh_token_user_id ON public.sa_system_refresh_token USING btree (user_id);


--
-- Name: ix_sa_system_role_delete_time; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX ix_sa_system_role_delete_time ON public.sa_system_role USING btree (delete_time);


--
-- Name: ix_sa_system_role_menu_role_id; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX ix_sa_system_role_menu_role_id ON public.sa_system_role_menu USING btree (role_id);


--
-- Name: ix_sa_system_user_delete_time; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX ix_sa_system_user_delete_time ON public.sa_system_user USING btree (delete_time);


--
-- Name: ix_sa_system_user_dept_id; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX ix_sa_system_user_dept_id ON public.sa_system_user USING btree (dept_id);


--
-- Name: ix_sa_system_user_role_user_id; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX ix_sa_system_user_role_user_id ON public.sa_system_user_role USING btree (user_id);


--
-- Name: uk_agent_protocol; Type: INDEX; Schema: public; Owner: -
--

CREATE UNIQUE INDEX uk_agent_protocol ON public.remote_endpoints USING btree (agent_id, protocol);


--
-- Name: uk_agent_protocol_1; Type: INDEX; Schema: public; Owner: -
--

CREATE UNIQUE INDEX uk_agent_protocol_1 ON public.remote_endpoints USING btree (agent_id, protocol);


--
-- Name: uk_alerts_active; Type: INDEX; Schema: public; Owner: -
--

CREATE UNIQUE INDEX uk_alerts_active ON public.alerts USING btree (dedup_key) WHERE (closed_at IS NULL);


--
-- Name: uniq_ai_provider_model; Type: INDEX; Schema: public; Owner: -
--

CREATE UNIQUE INDEX uniq_ai_provider_model ON public.sa_ai_models USING btree (provider_id, name);


--
-- Name: uniq_sec_threat; Type: INDEX; Schema: public; Owner: -
--

CREATE UNIQUE INDEX uniq_sec_threat ON public.sec_threat_findings USING btree (kind, name);


--
-- Name: ux_sa_system_config_key; Type: INDEX; Schema: public; Owner: -
--

CREATE UNIQUE INDEX ux_sa_system_config_key ON public.sa_system_config USING btree (key);


--
-- Name: ux_sa_system_dict_type_code; Type: INDEX; Schema: public; Owner: -
--

CREATE UNIQUE INDEX ux_sa_system_dict_type_code ON public.sa_system_dict_type USING btree (code);


--
-- Name: ux_sa_system_notice_read; Type: INDEX; Schema: public; Owner: -
--

CREATE UNIQUE INDEX ux_sa_system_notice_read ON public.sa_system_notice_read USING btree (notice_id, user_id);


--
-- Name: ux_sa_system_refresh_token_hash; Type: INDEX; Schema: public; Owner: -
--

CREATE UNIQUE INDEX ux_sa_system_refresh_token_hash ON public.sa_system_refresh_token USING btree (token_hash);


--
-- Name: ux_sa_system_role_code; Type: INDEX; Schema: public; Owner: -
--

CREATE UNIQUE INDEX ux_sa_system_role_code ON public.sa_system_role USING btree (code);


--
-- Name: ux_sa_system_role_dept; Type: INDEX; Schema: public; Owner: -
--

CREATE UNIQUE INDEX ux_sa_system_role_dept ON public.sa_system_role_dept USING btree (role_id, dept_id);


--
-- Name: ux_sa_system_role_menu; Type: INDEX; Schema: public; Owner: -
--

CREATE UNIQUE INDEX ux_sa_system_role_menu ON public.sa_system_role_menu USING btree (role_id, menu_id);


--
-- Name: ux_sa_system_user_dept; Type: INDEX; Schema: public; Owner: -
--

CREATE UNIQUE INDEX ux_sa_system_user_dept ON public.sa_system_user_dept USING btree (user_id, dept_id);


--
-- Name: ux_sa_system_user_menu; Type: INDEX; Schema: public; Owner: -
--

CREATE UNIQUE INDEX ux_sa_system_user_menu ON public.sa_system_user_menu USING btree (user_id, menu_id, tenant_id);


--
-- Name: ux_sa_system_user_post; Type: INDEX; Schema: public; Owner: -
--

CREATE UNIQUE INDEX ux_sa_system_user_post ON public.sa_system_user_post USING btree (user_id, post_id);


--
-- Name: ux_sa_system_user_role; Type: INDEX; Schema: public; Owner: -
--

CREATE UNIQUE INDEX ux_sa_system_user_role ON public.sa_system_user_role USING btree (user_id, role_id);


--
-- Name: ux_sa_system_user_tenant; Type: INDEX; Schema: public; Owner: -
--

CREATE UNIQUE INDEX ux_sa_system_user_tenant ON public.sa_system_user_tenant USING btree (user_id, tenant_id);


--
-- Name: ux_sa_system_user_username; Type: INDEX; Schema: public; Owner: -
--

CREATE UNIQUE INDEX ux_sa_system_user_username ON public.sa_system_user USING btree (username);


--
-- PostgreSQL database dump complete
--

\unrestrict RAHF0ki8bgSJzbMb3itXHOTEVif4w8gWZHUlpcHQr9YanikkTsRLo4WBRbFZUaD

