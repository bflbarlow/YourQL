export namespace engine {
	
	export class AgentLoopConfig {
	    tool_query_database_desc: string;
	    tool_query_database_sql_desc: string;
	    tool_query_database_is_exploration_desc: string;
	    tool_query_database_reasoning_desc: string;
	    tool_respond_to_user_desc: string;
	    tool_respond_to_user_text_desc: string;
	    tool_render_chart_desc: string;
	    tool_render_chart_config_desc: string;
	    instruction_1: string;
	    instruction_2: string;
	    instruction_2a: string;
	    instruction_2b: string;
	    instruction_2c: string;
	    instruction_3: string;
	    instruction_4: string;
	    instruction_5: string;
	    instruction_6: string;
	    safety_preamble: string;
	    safety_strict: string;
	    safety_moderate: string;
	    safety_relaxed: string;
	    safety_footer: string;
	    safety_oneshot: string;
	    charts_intro: string;
	    charts_format: string;
	    charts_timing: string;
	    persona_fallback: string;
	    response_parse_error: string;
	    response_exploration_exhausted: string;
	    response_safety_rejected: string;
	    response_oneshot_violation: string;
	    response_unknown_tool: string;
	    response_render_chart_no_pending: string;
	    response_render_chart_parse_error: string;
	    response_respond_parse_error: string;
	    response_loop_exhausted: string;
	    response_empty_truncated: string;
	    response_reasoning_starved: string;
	    response_context_overflow: string;
	    response_summarization_requires_final_query: string;
	    response_query_error_requires_retry: string;
	    response_too_many_tools_per_round: string;
	
	    static createFrom(source: any = {}) {
	        return new AgentLoopConfig(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.tool_query_database_desc = source["tool_query_database_desc"];
	        this.tool_query_database_sql_desc = source["tool_query_database_sql_desc"];
	        this.tool_query_database_is_exploration_desc = source["tool_query_database_is_exploration_desc"];
	        this.tool_query_database_reasoning_desc = source["tool_query_database_reasoning_desc"];
	        this.tool_respond_to_user_desc = source["tool_respond_to_user_desc"];
	        this.tool_respond_to_user_text_desc = source["tool_respond_to_user_text_desc"];
	        this.tool_render_chart_desc = source["tool_render_chart_desc"];
	        this.tool_render_chart_config_desc = source["tool_render_chart_config_desc"];
	        this.instruction_1 = source["instruction_1"];
	        this.instruction_2 = source["instruction_2"];
	        this.instruction_2a = source["instruction_2a"];
	        this.instruction_2b = source["instruction_2b"];
	        this.instruction_2c = source["instruction_2c"];
	        this.instruction_3 = source["instruction_3"];
	        this.instruction_4 = source["instruction_4"];
	        this.instruction_5 = source["instruction_5"];
	        this.instruction_6 = source["instruction_6"];
	        this.safety_preamble = source["safety_preamble"];
	        this.safety_strict = source["safety_strict"];
	        this.safety_moderate = source["safety_moderate"];
	        this.safety_relaxed = source["safety_relaxed"];
	        this.safety_footer = source["safety_footer"];
	        this.safety_oneshot = source["safety_oneshot"];
	        this.charts_intro = source["charts_intro"];
	        this.charts_format = source["charts_format"];
	        this.charts_timing = source["charts_timing"];
	        this.persona_fallback = source["persona_fallback"];
	        this.response_parse_error = source["response_parse_error"];
	        this.response_exploration_exhausted = source["response_exploration_exhausted"];
	        this.response_safety_rejected = source["response_safety_rejected"];
	        this.response_oneshot_violation = source["response_oneshot_violation"];
	        this.response_unknown_tool = source["response_unknown_tool"];
	        this.response_render_chart_no_pending = source["response_render_chart_no_pending"];
	        this.response_render_chart_parse_error = source["response_render_chart_parse_error"];
	        this.response_respond_parse_error = source["response_respond_parse_error"];
	        this.response_loop_exhausted = source["response_loop_exhausted"];
	        this.response_empty_truncated = source["response_empty_truncated"];
	        this.response_reasoning_starved = source["response_reasoning_starved"];
	        this.response_context_overflow = source["response_context_overflow"];
	        this.response_summarization_requires_final_query = source["response_summarization_requires_final_query"];
	        this.response_query_error_requires_retry = source["response_query_error_requires_retry"];
	        this.response_too_many_tools_per_round = source["response_too_many_tools_per_round"];
	    }
	}

}

export namespace main {
	
	export class AgentLoopConfigField {
	    key: string;
	    label: string;
	    description: string;
	    section: string;
	
	    static createFrom(source: any = {}) {
	        return new AgentLoopConfigField(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.key = source["key"];
	        this.label = source["label"];
	        this.description = source["description"];
	        this.section = source["section"];
	    }
	}
	export class AgentLoopConfigJSON {
	    config?: engine.AgentLoopConfig;
	    fields: AgentLoopConfigField[];
	
	    static createFrom(source: any = {}) {
	        return new AgentLoopConfigJSON(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.config = this.convertValues(source["config"], engine.AgentLoopConfig);
	        this.fields = this.convertValues(source["fields"], AgentLoopConfigField);
	    }
	
		convertValues(a: any, classs: any, asMap: boolean = false): any {
		    if (!a) {
		        return a;
		    }
		    if (a.slice && a.map) {
		        return (a as any[]).map(elem => this.convertValues(elem, classs));
		    } else if ("object" === typeof a) {
		        if (asMap) {
		            for (const key of Object.keys(a)) {
		                a[key] = new classs(a[key]);
		            }
		            return a;
		        }
		        return new classs(a);
		    }
		    return a;
		}
	}
	export class ConnectionInfo {
	    name: string;
	    dialect: string;
	
	    static createFrom(source: any = {}) {
	        return new ConnectionInfo(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.name = source["name"];
	        this.dialect = source["dialect"];
	    }
	}
	export class DataSourceSetting {
	    id: number;
	    name: string;
	    type: string;
	    host?: string;
	    port?: number;
	    database?: string;
	    username?: string;
	    sslMode?: string;
	    is_default: boolean;
	    is_active: boolean;
	    archived: boolean;
	    exploration_allowed: boolean;
	    max_exploration_rounds: number;
	    exploration_safety: string;
	    config?: string;
	    extra?: string;
	    file_path?: string;
	    file_type?: string;
	
	    static createFrom(source: any = {}) {
	        return new DataSourceSetting(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.id = source["id"];
	        this.name = source["name"];
	        this.type = source["type"];
	        this.host = source["host"];
	        this.port = source["port"];
	        this.database = source["database"];
	        this.username = source["username"];
	        this.sslMode = source["sslMode"];
	        this.is_default = source["is_default"];
	        this.is_active = source["is_active"];
	        this.archived = source["archived"];
	        this.exploration_allowed = source["exploration_allowed"];
	        this.max_exploration_rounds = source["max_exploration_rounds"];
	        this.exploration_safety = source["exploration_safety"];
	        this.config = source["config"];
	        this.extra = source["extra"];
	        this.file_path = source["file_path"];
	        this.file_type = source["file_type"];
	    }
	}
	export class GeneralSettings {
	    app_name: string;
	    app_version: string;
	    default_llm_provider: string;
	    theme: string;
	    accent: string;
	    scale: string;
	    language: string;
	
	    static createFrom(source: any = {}) {
	        return new GeneralSettings(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.app_name = source["app_name"];
	        this.app_version = source["app_version"];
	        this.default_llm_provider = source["default_llm_provider"];
	        this.theme = source["theme"];
	        this.accent = source["accent"];
	        this.scale = source["scale"];
	        this.language = source["language"];
	    }
	}
	export class LLMProviderSetting {
	    id: number;
	    name: string;
	    provider: string;
	    model?: string;
	    baseURL?: string;
	    is_default: boolean;
	    is_active: boolean;
	    archived: boolean;
	    maxTokens: number;
	    modelMaxTokens: number;
	    contextWindow: number;
	    reasoningEffort: string;
	
	    static createFrom(source: any = {}) {
	        return new LLMProviderSetting(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.id = source["id"];
	        this.name = source["name"];
	        this.provider = source["provider"];
	        this.model = source["model"];
	        this.baseURL = source["baseURL"];
	        this.is_default = source["is_default"];
	        this.is_active = source["is_active"];
	        this.archived = source["archived"];
	        this.maxTokens = source["maxTokens"];
	        this.modelMaxTokens = source["modelMaxTokens"];
	        this.contextWindow = source["contextWindow"];
	        this.reasoningEffort = source["reasoningEffort"];
	    }
	}
	export class SchemaColumnPreview {
	    name: string;
	    data_type: string;
	    is_primary_key: boolean;
	    is_nullable: boolean;
	
	    static createFrom(source: any = {}) {
	        return new SchemaColumnPreview(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.name = source["name"];
	        this.data_type = source["data_type"];
	        this.is_primary_key = source["is_primary_key"];
	        this.is_nullable = source["is_nullable"];
	    }
	}
	export class SchemaTablePreview {
	    name: string;
	    row_count: number;
	    columns: SchemaColumnPreview[];
	    indexes: number;
	    foreign_keys: number;
	
	    static createFrom(source: any = {}) {
	        return new SchemaTablePreview(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.name = source["name"];
	        this.row_count = source["row_count"];
	        this.columns = this.convertValues(source["columns"], SchemaColumnPreview);
	        this.indexes = source["indexes"];
	        this.foreign_keys = source["foreign_keys"];
	    }
	
		convertValues(a: any, classs: any, asMap: boolean = false): any {
		    if (!a) {
		        return a;
		    }
		    if (a.slice && a.map) {
		        return (a as any[]).map(elem => this.convertValues(elem, classs));
		    } else if ("object" === typeof a) {
		        if (asMap) {
		            for (const key of Object.keys(a)) {
		                a[key] = new classs(a[key]);
		            }
		            return a;
		        }
		        return new classs(a);
		    }
		    return a;
		}
	}
	export class SchemaPreview {
	    connection_name: string;
	    total_tables: number;
	    tables: SchemaTablePreview[];
	
	    static createFrom(source: any = {}) {
	        return new SchemaPreview(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.connection_name = source["connection_name"];
	        this.total_tables = source["total_tables"];
	        this.tables = this.convertValues(source["tables"], SchemaTablePreview);
	    }
	
		convertValues(a: any, classs: any, asMap: boolean = false): any {
		    if (!a) {
		        return a;
		    }
		    if (a.slice && a.map) {
		        return (a as any[]).map(elem => this.convertValues(elem, classs));
		    } else if ("object" === typeof a) {
		        if (asMap) {
		            for (const key of Object.keys(a)) {
		                a[key] = new classs(a[key]);
		            }
		            return a;
		        }
		        return new classs(a);
		    }
		    return a;
		}
	}

}

export namespace models {
	
	export class Conversation {
	    id: number;
	    title?: string;
	    llm_provider_id?: number;
	    data_source_id?: number;
	    status: string;
	    max_messages: number;
	    max_context_messages: number;
	    pinned: boolean;
	    // Go type: time
	    created_at: any;
	    // Go type: time
	    updated_at: any;
	    // Go type: time
	    deleted_at?: any;
	    tech_details: boolean;
	    context_details: boolean;
	    summarize: boolean;
	    viz_enabled: boolean;
	    streaming_enabled: boolean;
	    tags?: string[];
	
	    static createFrom(source: any = {}) {
	        return new Conversation(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.id = source["id"];
	        this.title = source["title"];
	        this.llm_provider_id = source["llm_provider_id"];
	        this.data_source_id = source["data_source_id"];
	        this.status = source["status"];
	        this.max_messages = source["max_messages"];
	        this.max_context_messages = source["max_context_messages"];
	        this.pinned = source["pinned"];
	        this.created_at = this.convertValues(source["created_at"], null);
	        this.updated_at = this.convertValues(source["updated_at"], null);
	        this.deleted_at = this.convertValues(source["deleted_at"], null);
	        this.tech_details = source["tech_details"];
	        this.context_details = source["context_details"];
	        this.summarize = source["summarize"];
	        this.viz_enabled = source["viz_enabled"];
	        this.streaming_enabled = source["streaming_enabled"];
	        this.tags = source["tags"];
	    }
	
		convertValues(a: any, classs: any, asMap: boolean = false): any {
		    if (!a) {
		        return a;
		    }
		    if (a.slice && a.map) {
		        return (a as any[]).map(elem => this.convertValues(elem, classs));
		    } else if ("object" === typeof a) {
		        if (asMap) {
		            for (const key of Object.keys(a)) {
		                a[key] = new classs(a[key]);
		            }
		            return a;
		        }
		        return new classs(a);
		    }
		    return a;
		}
	}
	export class ConversationMessage {
	    id: number;
	    conversation_id: number;
	    role: string;
	    content: string;
	    llm_content?: string;
	    sql_results?: string;
	    metadata?: string;
	    tool_transcript?: string;
	    // Go type: time
	    created_at: any;
	
	    static createFrom(source: any = {}) {
	        return new ConversationMessage(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.id = source["id"];
	        this.conversation_id = source["conversation_id"];
	        this.role = source["role"];
	        this.content = source["content"];
	        this.llm_content = source["llm_content"];
	        this.sql_results = source["sql_results"];
	        this.metadata = source["metadata"];
	        this.tool_transcript = source["tool_transcript"];
	        this.created_at = this.convertValues(source["created_at"], null);
	    }
	
		convertValues(a: any, classs: any, asMap: boolean = false): any {
		    if (!a) {
		        return a;
		    }
		    if (a.slice && a.map) {
		        return (a as any[]).map(elem => this.convertValues(elem, classs));
		    } else if ("object" === typeof a) {
		        if (asMap) {
		            for (const key of Object.keys(a)) {
		                a[key] = new classs(a[key]);
		            }
		            return a;
		        }
		        return new classs(a);
		    }
		    return a;
		}
	}
	export class DiscussionDefaults {
	    llm_provider_id?: number;
	    data_source_id?: number;
	    max_context_messages?: number;
	    max_messages?: number;
	    summarize?: boolean;
	    viz_enabled?: boolean;
	    tech_details?: boolean;
	    context_details?: boolean;
	    streaming_enabled?: boolean;
	
	    static createFrom(source: any = {}) {
	        return new DiscussionDefaults(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.llm_provider_id = source["llm_provider_id"];
	        this.data_source_id = source["data_source_id"];
	        this.max_context_messages = source["max_context_messages"];
	        this.max_messages = source["max_messages"];
	        this.summarize = source["summarize"];
	        this.viz_enabled = source["viz_enabled"];
	        this.tech_details = source["tech_details"];
	        this.context_details = source["context_details"];
	        this.streaming_enabled = source["streaming_enabled"];
	    }
	}
	export class Skill {
	    id: number;
	    name: string;
	    markdown_content: string;
	    is_active: boolean;
	    // Go type: time
	    created_at: any;
	    // Go type: time
	    updated_at: any;
	
	    static createFrom(source: any = {}) {
	        return new Skill(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.id = source["id"];
	        this.name = source["name"];
	        this.markdown_content = source["markdown_content"];
	        this.is_active = source["is_active"];
	        this.created_at = this.convertValues(source["created_at"], null);
	        this.updated_at = this.convertValues(source["updated_at"], null);
	    }
	
		convertValues(a: any, classs: any, asMap: boolean = false): any {
		    if (!a) {
		        return a;
		    }
		    if (a.slice && a.map) {
		        return (a as any[]).map(elem => this.convertValues(elem, classs));
		    } else if ("object" === typeof a) {
		        if (asMap) {
		            for (const key of Object.keys(a)) {
		                a[key] = new classs(a[key]);
		            }
		            return a;
		        }
		        return new classs(a);
		    }
		    return a;
		}
	}
	export class VizPage {
	    id: number;
	    name: string;
	    description: string;
	    prompt?: string;
	    data_source_id: number;
	    yaml_text: string;
	    sql_text: string;
	    html_text: string;
	    manifest_json: string;
	    bundle_hash: string;
	    query_count: number;
	    library_ids: string;
	    llm_provider_id?: number;
	    refresh_mode: string;
	    refresh_interval_seconds: number;
	    last_run_id?: number;
	    // Go type: time
	    last_run_at?: any;
	    last_run_status: string;
	    last_run_error?: string;
	    last_run_duration_ms: number;
	    last_row_count: number;
	    pinned: boolean;
	    status: string;
	    version: number;
	    tags?: string[];
	    // Go type: time
	    created_at: any;
	    // Go type: time
	    updated_at: any;
	    // Go type: time
	    deleted_at?: any;
	
	    static createFrom(source: any = {}) {
	        return new VizPage(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.id = source["id"];
	        this.name = source["name"];
	        this.description = source["description"];
	        this.prompt = source["prompt"];
	        this.data_source_id = source["data_source_id"];
	        this.yaml_text = source["yaml_text"];
	        this.sql_text = source["sql_text"];
	        this.html_text = source["html_text"];
	        this.manifest_json = source["manifest_json"];
	        this.bundle_hash = source["bundle_hash"];
	        this.query_count = source["query_count"];
	        this.library_ids = source["library_ids"];
	        this.llm_provider_id = source["llm_provider_id"];
	        this.refresh_mode = source["refresh_mode"];
	        this.refresh_interval_seconds = source["refresh_interval_seconds"];
	        this.last_run_id = source["last_run_id"];
	        this.last_run_at = this.convertValues(source["last_run_at"], null);
	        this.last_run_status = source["last_run_status"];
	        this.last_run_error = source["last_run_error"];
	        this.last_run_duration_ms = source["last_run_duration_ms"];
	        this.last_row_count = source["last_row_count"];
	        this.pinned = source["pinned"];
	        this.status = source["status"];
	        this.version = source["version"];
	        this.tags = source["tags"];
	        this.created_at = this.convertValues(source["created_at"], null);
	        this.updated_at = this.convertValues(source["updated_at"], null);
	        this.deleted_at = this.convertValues(source["deleted_at"], null);
	    }
	
		convertValues(a: any, classs: any, asMap: boolean = false): any {
		    if (!a) {
		        return a;
		    }
		    if (a.slice && a.map) {
		        return (a as any[]).map(elem => this.convertValues(elem, classs));
		    } else if ("object" === typeof a) {
		        if (asMap) {
		            for (const key of Object.keys(a)) {
		                a[key] = new classs(a[key]);
		            }
		            return a;
		        }
		        return new classs(a);
		    }
		    return a;
		}
	}
	export class VizPageChatMessage {
	    id: number;
	    viz_page_id: number;
	    role: string;
	    content: string;
	    // Go type: time
	    created_at: any;
	
	    static createFrom(source: any = {}) {
	        return new VizPageChatMessage(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.id = source["id"];
	        this.viz_page_id = source["viz_page_id"];
	        this.role = source["role"];
	        this.content = source["content"];
	        this.created_at = this.convertValues(source["created_at"], null);
	    }
	
		convertValues(a: any, classs: any, asMap: boolean = false): any {
		    if (!a) {
		        return a;
		    }
		    if (a.slice && a.map) {
		        return (a as any[]).map(elem => this.convertValues(elem, classs));
		    } else if ("object" === typeof a) {
		        if (asMap) {
		            for (const key of Object.keys(a)) {
		                a[key] = new classs(a[key]);
		            }
		            return a;
		        }
		        return new classs(a);
		    }
		    return a;
		}
	}
	export class VizPageParameter {
	    id: number;
	    viz_page_id: number;
	    name: string;
	    type: string;
	    label: string;
	    default_value: string;
	    required: boolean;
	    options_json: string;
	    sort_order: number;
	
	    static createFrom(source: any = {}) {
	        return new VizPageParameter(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.id = source["id"];
	        this.viz_page_id = source["viz_page_id"];
	        this.name = source["name"];
	        this.type = source["type"];
	        this.label = source["label"];
	        this.default_value = source["default_value"];
	        this.required = source["required"];
	        this.options_json = source["options_json"];
	        this.sort_order = source["sort_order"];
	    }
	}
	export class VizPagePublication {
	    id: number;
	    viz_page_id: number;
	    remote_url: string;
	    remote_id: string;
	    bundle_hash: string;
	    mode: string;
	    visibility: string;
	    status: string;
	    error_message?: string;
	    // Go type: time
	    published_at?: any;
	    // Go type: time
	    updated_at: any;
	
	    static createFrom(source: any = {}) {
	        return new VizPagePublication(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.id = source["id"];
	        this.viz_page_id = source["viz_page_id"];
	        this.remote_url = source["remote_url"];
	        this.remote_id = source["remote_id"];
	        this.bundle_hash = source["bundle_hash"];
	        this.mode = source["mode"];
	        this.visibility = source["visibility"];
	        this.status = source["status"];
	        this.error_message = source["error_message"];
	        this.published_at = this.convertValues(source["published_at"], null);
	        this.updated_at = this.convertValues(source["updated_at"], null);
	    }
	
		convertValues(a: any, classs: any, asMap: boolean = false): any {
		    if (!a) {
		        return a;
		    }
		    if (a.slice && a.map) {
		        return (a as any[]).map(elem => this.convertValues(elem, classs));
		    } else if ("object" === typeof a) {
		        if (asMap) {
		            for (const key of Object.keys(a)) {
		                a[key] = new classs(a[key]);
		            }
		            return a;
		        }
		        return new classs(a);
		    }
		    return a;
		}
	}
	export class VizPageRun {
	    id: number;
	    viz_page_id: number;
	    trigger: string;
	    status: string;
	    bundle_hash: string;
	    sql_text: string;
	    parameter_values_json: string;
	    result_json?: string;
	    result_meta_json?: string;
	    row_count: number;
	    duration_ms: number;
	    error_message?: string;
	    // Go type: time
	    started_at: any;
	    // Go type: time
	    finished_at?: any;
	    // Go type: time
	    created_at: any;
	
	    static createFrom(source: any = {}) {
	        return new VizPageRun(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.id = source["id"];
	        this.viz_page_id = source["viz_page_id"];
	        this.trigger = source["trigger"];
	        this.status = source["status"];
	        this.bundle_hash = source["bundle_hash"];
	        this.sql_text = source["sql_text"];
	        this.parameter_values_json = source["parameter_values_json"];
	        this.result_json = source["result_json"];
	        this.result_meta_json = source["result_meta_json"];
	        this.row_count = source["row_count"];
	        this.duration_ms = source["duration_ms"];
	        this.error_message = source["error_message"];
	        this.started_at = this.convertValues(source["started_at"], null);
	        this.finished_at = this.convertValues(source["finished_at"], null);
	        this.created_at = this.convertValues(source["created_at"], null);
	    }
	
		convertValues(a: any, classs: any, asMap: boolean = false): any {
		    if (!a) {
		        return a;
		    }
		    if (a.slice && a.map) {
		        return (a as any[]).map(elem => this.convertValues(elem, classs));
		    } else if ("object" === typeof a) {
		        if (asMap) {
		            for (const key of Object.keys(a)) {
		                a[key] = new classs(a[key]);
		            }
		            return a;
		        }
		        return new classs(a);
		    }
		    return a;
		}
	}
	export class VizPageUserAsset {
	    id: number;
	    viz_page_id: number;
	    name: string;
	    media_type: string;
	    sha256: string;
	    size_bytes: number;
	    // Go type: time
	    created_at: any;
	
	    static createFrom(source: any = {}) {
	        return new VizPageUserAsset(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.id = source["id"];
	        this.viz_page_id = source["viz_page_id"];
	        this.name = source["name"];
	        this.media_type = source["media_type"];
	        this.sha256 = source["sha256"];
	        this.size_bytes = source["size_bytes"];
	        this.created_at = this.convertValues(source["created_at"], null);
	    }
	
		convertValues(a: any, classs: any, asMap: boolean = false): any {
		    if (!a) {
		        return a;
		    }
		    if (a.slice && a.map) {
		        return (a as any[]).map(elem => this.convertValues(elem, classs));
		    } else if ("object" === typeof a) {
		        if (asMap) {
		            for (const key of Object.keys(a)) {
		                a[key] = new classs(a[key]);
		            }
		            return a;
		        }
		        return new classs(a);
		    }
		    return a;
		}
	}

}

export namespace services {
	
	export class ActiveDatabaseInfo {
	    path: string;
	    is_default: boolean;
	
	    static createFrom(source: any = {}) {
	        return new ActiveDatabaseInfo(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.path = source["path"];
	        this.is_default = source["is_default"];
	    }
	}
	export class DBTypeInfo {
	    type: string;
	    display_name: string;
	    default_port: number;
	
	    static createFrom(source: any = {}) {
	        return new DBTypeInfo(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.type = source["type"];
	        this.display_name = source["display_name"];
	        this.default_port = source["default_port"];
	    }
	}
	export class LibraryEntry {
	    id: string;
	    version: string;
	    global: string;
	    js_url: string;
	    css_url?: string;
	    integrity?: string;
	    license: string;
	    vendored: boolean;
	
	    static createFrom(source: any = {}) {
	        return new LibraryEntry(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.id = source["id"];
	        this.version = source["version"];
	        this.global = source["global"];
	        this.js_url = source["js_url"];
	        this.css_url = source["css_url"];
	        this.integrity = source["integrity"];
	        this.license = source["license"];
	        this.vendored = source["vendored"];
	    }
	}
	export class UpdateInfo {
	    current_version: string;
	    latest_version: string;
	    update_available: boolean;
	    release_notes: string;
	    download_url: string;
	    asset_checksum: string;
	    published_at: string;
	
	    static createFrom(source: any = {}) {
	        return new UpdateInfo(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.current_version = source["current_version"];
	        this.latest_version = source["latest_version"];
	        this.update_available = source["update_available"];
	        this.release_notes = source["release_notes"];
	        this.download_url = source["download_url"];
	        this.asset_checksum = source["asset_checksum"];
	        this.published_at = source["published_at"];
	    }
	}
	export class VizPageAssetAddResult {
	    added: models.VizPageUserAsset[];
	    problems: string[];
	    assets: models.VizPageUserAsset[];
	
	    static createFrom(source: any = {}) {
	        return new VizPageAssetAddResult(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.added = this.convertValues(source["added"], models.VizPageUserAsset);
	        this.problems = source["problems"];
	        this.assets = this.convertValues(source["assets"], models.VizPageUserAsset);
	    }
	
		convertValues(a: any, classs: any, asMap: boolean = false): any {
		    if (!a) {
		        return a;
		    }
		    if (a.slice && a.map) {
		        return (a as any[]).map(elem => this.convertValues(elem, classs));
		    } else if ("object" === typeof a) {
		        if (asMap) {
		            for (const key of Object.keys(a)) {
		                a[key] = new classs(a[key]);
		            }
		            return a;
		        }
		        return new classs(a);
		    }
		    return a;
		}
	}
	export class VizPageBuilderTurn {
	    role: string;
	    content: string;
	
	    static createFrom(source: any = {}) {
	        return new VizPageBuilderTurn(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.role = source["role"];
	        this.content = source["content"];
	    }
	}
	export class VizPageInput {
	    yaml_text: string;
	    sql_text: string;
	    html_text: string;
	    llm_provider_id?: number;
	    prompt?: string;
	
	    static createFrom(source: any = {}) {
	        return new VizPageInput(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.yaml_text = source["yaml_text"];
	        this.sql_text = source["sql_text"];
	        this.html_text = source["html_text"];
	        this.llm_provider_id = source["llm_provider_id"];
	        this.prompt = source["prompt"];
	    }
	}
	export class VizPageBuilderConfig {
	    data_source_id: number;
	    provider_id?: number;
	    prompt: string;
	    description: string;
	    current?: VizPageInput;
	    theme: string;
	    max_iterations: number;
	    viz_page_id?: number;
	    history?: VizPageBuilderTurn[];
	
	    static createFrom(source: any = {}) {
	        return new VizPageBuilderConfig(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.data_source_id = source["data_source_id"];
	        this.provider_id = source["provider_id"];
	        this.prompt = source["prompt"];
	        this.description = source["description"];
	        this.current = this.convertValues(source["current"], VizPageInput);
	        this.theme = source["theme"];
	        this.max_iterations = source["max_iterations"];
	        this.viz_page_id = source["viz_page_id"];
	        this.history = this.convertValues(source["history"], VizPageBuilderTurn);
	    }
	
		convertValues(a: any, classs: any, asMap: boolean = false): any {
		    if (!a) {
		        return a;
		    }
		    if (a.slice && a.map) {
		        return (a as any[]).map(elem => this.convertValues(elem, classs));
		    } else if ("object" === typeof a) {
		        if (asMap) {
		            for (const key of Object.keys(a)) {
		                a[key] = new classs(a[key]);
		            }
		            return a;
		        }
		        return new classs(a);
		    }
		    return a;
		}
	}
	export class VizPageRefreshResult {
	    viz_page_id: number;
	    run_id: number;
	    status: string;
	    bundle_hash: string;
	    document: string;
	    nonce: string;
	    payload?: vizpages.Payload;
	    query_meta: vizpages.QueryMeta[];
	    row_count: number;
	    duration_ms: number;
	    error?: vizpages.RunError;
	
	    static createFrom(source: any = {}) {
	        return new VizPageRefreshResult(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.viz_page_id = source["viz_page_id"];
	        this.run_id = source["run_id"];
	        this.status = source["status"];
	        this.bundle_hash = source["bundle_hash"];
	        this.document = source["document"];
	        this.nonce = source["nonce"];
	        this.payload = this.convertValues(source["payload"], vizpages.Payload);
	        this.query_meta = this.convertValues(source["query_meta"], vizpages.QueryMeta);
	        this.row_count = source["row_count"];
	        this.duration_ms = source["duration_ms"];
	        this.error = this.convertValues(source["error"], vizpages.RunError);
	    }
	
		convertValues(a: any, classs: any, asMap: boolean = false): any {
		    if (!a) {
		        return a;
		    }
		    if (a.slice && a.map) {
		        return (a as any[]).map(elem => this.convertValues(elem, classs));
		    } else if ("object" === typeof a) {
		        if (asMap) {
		            for (const key of Object.keys(a)) {
		                a[key] = new classs(a[key]);
		            }
		            return a;
		        }
		        return new classs(a);
		    }
		    return a;
		}
	}
	export class VizPageBuilderResult {
	    yaml_text: string;
	    sql_text: string;
	    html_text: string;
	    summary: string;
	    viz_page_id?: number;
	    preview?: VizPageRefreshResult;
	    validation?: vizpages.ValidationError[];
	    llm_provider_id?: number;
	
	    static createFrom(source: any = {}) {
	        return new VizPageBuilderResult(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.yaml_text = source["yaml_text"];
	        this.sql_text = source["sql_text"];
	        this.html_text = source["html_text"];
	        this.summary = source["summary"];
	        this.viz_page_id = source["viz_page_id"];
	        this.preview = this.convertValues(source["preview"], VizPageRefreshResult);
	        this.validation = this.convertValues(source["validation"], vizpages.ValidationError);
	        this.llm_provider_id = source["llm_provider_id"];
	    }
	
		convertValues(a: any, classs: any, asMap: boolean = false): any {
		    if (!a) {
		        return a;
		    }
		    if (a.slice && a.map) {
		        return (a as any[]).map(elem => this.convertValues(elem, classs));
		    } else if ("object" === typeof a) {
		        if (asMap) {
		            for (const key of Object.keys(a)) {
		                a[key] = new classs(a[key]);
		            }
		            return a;
		        }
		        return new classs(a);
		    }
		    return a;
		}
	}
	
	export class VizPageChatResult {
	    page?: models.VizPage;
	    messages: models.VizPageChatMessage[];
	    updated: boolean;
	    validation?: vizpages.ValidationError[];
	
	    static createFrom(source: any = {}) {
	        return new VizPageChatResult(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.page = this.convertValues(source["page"], models.VizPage);
	        this.messages = this.convertValues(source["messages"], models.VizPageChatMessage);
	        this.updated = source["updated"];
	        this.validation = this.convertValues(source["validation"], vizpages.ValidationError);
	    }
	
		convertValues(a: any, classs: any, asMap: boolean = false): any {
		    if (!a) {
		        return a;
		    }
		    if (a.slice && a.map) {
		        return (a as any[]).map(elem => this.convertValues(elem, classs));
		    } else if ("object" === typeof a) {
		        if (asMap) {
		            for (const key of Object.keys(a)) {
		                a[key] = new classs(a[key]);
		            }
		            return a;
		        }
		        return new classs(a);
		    }
		    return a;
		}
	}
	
	export class VizPageQueryFile {
	    name: string;
	    sql: string;
	    sort_order: number;
	
	    static createFrom(source: any = {}) {
	        return new VizPageQueryFile(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.name = source["name"];
	        this.sql = source["sql"];
	        this.sort_order = source["sort_order"];
	    }
	}
	
	export class VizPageSettingsInput {
	    name: string;
	    description: string;
	    data_source_id: number;
	    llm_provider_id?: number;
	    refresh_mode: string;
	    refresh_interval_seconds: number;
	    status: string;
	
	    static createFrom(source: any = {}) {
	        return new VizPageSettingsInput(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.name = source["name"];
	        this.description = source["description"];
	        this.data_source_id = source["data_source_id"];
	        this.llm_provider_id = source["llm_provider_id"];
	        this.refresh_mode = source["refresh_mode"];
	        this.refresh_interval_seconds = source["refresh_interval_seconds"];
	        this.status = source["status"];
	    }
	}

}

export namespace vizpages {
	
	export class PageInfo {
	    id: number;
	    name: string;
	    description: string;
	
	    static createFrom(source: any = {}) {
	        return new PageInfo(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.id = source["id"];
	        this.name = source["name"];
	        this.description = source["description"];
	    }
	}
	export class QueryResultData {
	    columns: string[];
	    rows: any[][];
	    index: Record<string, number>;
	    row_count: number;
	    truncated: boolean;
	    error?: string;
	
	    static createFrom(source: any = {}) {
	        return new QueryResultData(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.columns = source["columns"];
	        this.rows = source["rows"];
	        this.index = source["index"];
	        this.row_count = source["row_count"];
	        this.truncated = source["truncated"];
	        this.error = source["error"];
	    }
	}
	export class RunInfo {
	    id: number;
	    started_at: string;
	    duration_ms: number;
	    row_count: number;
	
	    static createFrom(source: any = {}) {
	        return new RunInfo(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.id = source["id"];
	        this.started_at = source["started_at"];
	        this.duration_ms = source["duration_ms"];
	        this.row_count = source["row_count"];
	    }
	}
	export class Payload {
	    schema: string;
	    version: number;
	    bundle: string;
	    name: string;
	    hash: string;
	    page: PageInfo;
	    bundle_hash: string;
	    params: Record<string, string>;
	    filters: Record<string, string>;
	    theme: string;
	    run: RunInfo;
	    queries: Record<string, QueryResultData>;
	
	    static createFrom(source: any = {}) {
	        return new Payload(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.schema = source["schema"];
	        this.version = source["version"];
	        this.bundle = source["bundle"];
	        this.name = source["name"];
	        this.hash = source["hash"];
	        this.page = this.convertValues(source["page"], PageInfo);
	        this.bundle_hash = source["bundle_hash"];
	        this.params = source["params"];
	        this.filters = source["filters"];
	        this.theme = source["theme"];
	        this.run = this.convertValues(source["run"], RunInfo);
	        this.queries = this.convertValues(source["queries"], QueryResultData, true);
	    }
	
		convertValues(a: any, classs: any, asMap: boolean = false): any {
		    if (!a) {
		        return a;
		    }
		    if (a.slice && a.map) {
		        return (a as any[]).map(elem => this.convertValues(elem, classs));
		    } else if ("object" === typeof a) {
		        if (asMap) {
		            for (const key of Object.keys(a)) {
		                a[key] = new classs(a[key]);
		            }
		            return a;
		        }
		        return new classs(a);
		    }
		    return a;
		}
	}
	export class QueryMeta {
	    name: string;
	    row_count: number;
	    duration_ms: number;
	    truncated: boolean;
	    error?: string;
	
	    static createFrom(source: any = {}) {
	        return new QueryMeta(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.name = source["name"];
	        this.row_count = source["row_count"];
	        this.duration_ms = source["duration_ms"];
	        this.truncated = source["truncated"];
	        this.error = source["error"];
	    }
	}
	
	export class RunError {
	    category: string;
	    message: string;
	
	    static createFrom(source: any = {}) {
	        return new RunError(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.category = source["category"];
	        this.message = source["message"];
	    }
	}
	
	export class ValidationError {
	    artifact: string;
	    field?: string;
	    message: string;
	
	    static createFrom(source: any = {}) {
	        return new ValidationError(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.artifact = source["artifact"];
	        this.field = source["field"];
	        this.message = source["message"];
	    }
	}

}

