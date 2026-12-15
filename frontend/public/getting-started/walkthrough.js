/* ==========================================================================
   YourQL walkthrough — the animated "how it works" chapter player.

   Self-contained: this single file holds BOTH the markup and the behavior, so
   any page can surface the animation with a mount point plus one script tag:

       <div data-walkthrough></div>
       <script src="walkthrough.js"></script>   <!-- or: defer, in <head> -->

   On load the script renders the player into every [data-walkthrough] element
   and then runs the timeline. Styling stays in the shared stylesheet
   (styles.css, sections 14b onward) and uses the site-wide design tokens, so
   no extra stylesheet is needed and nothing is duplicated per page.
   ========================================================================== */
(function () {
  'use strict';

  // ---- Markup ------------------------------------------------------------
  var TEMPLATE = `
      <section class="section" id="walkthrough" aria-labelledby="walkthrough-heading">
        <h2 id="walkthrough-heading" class="sr-only">Watch the full walkthrough, chapter by chapter</h2>
        <figure class="stage-figure player" aria-label="The full walkthrough, chapter by chapter: download and install the app, add a model and a data source, ask a question, fetch the database schema, send the context to a model, and run the SQL against the database.">
          <div class="player-stage" id="playerStage">
            <div class="wt-welcome" data-welcome-overlay aria-hidden="true"><span data-welcome-text></span></div>
            <div class="player-scene is-current" data-chapter="1">
    <div class="stage" id="stage1">
                <div class="stage-desc" data-desc aria-hidden="true">
                  <span class="stage-desc-item" data-step="download">Download and Install</span>
                  <span class="stage-desc-item" data-step="local">Run It Locally</span>
                </div>
                <div class="laptop">
                  <div class="laptop-lid">
                    <div class="laptop-screen">
                      <div class="desktop">
                        <div class="menubar">
                          <div class="menubar-group">
                            <span class="menubar-app"><span data-app-name="yourql">YourQL</span><span data-app-name="browser">Browser</span></span>
                            <span class="menubar-item">File</span>
                            <span class="menubar-item">Edit</span>
                            <span class="menubar-item">View</span>
                            <span class="menubar-item">Help</span>
                          </div>
                          <div class="menubar-group">
                            <span class="menubar-item">100%</span>
                            <span class="menubar-item menubar-clock">9:41 AM</span>
                          </div>
                        </div>

                        <!-- Browser window: the download page -->
                        <div class="browser-window" data-browser>
                          <div class="browser-chrome">
                            <div class="traffic">
                              <span class="tl tl-red"></span>
                              <span class="tl tl-yellow"></span>
                              <span class="tl tl-green"></span>
                            </div>
                            <div class="browser-url">yourquerylanguage.com/download</div>
                          </div>
                          <div class="browser-body">
                            <img class="browser-icon" src="images/yourql-appicon.png" alt="" width="256" height="256">
                            <div class="browser-title">Download YourQL</div>
                            <div class="browser-sub">Free - macOS/Windows/Linux</div>
                            <div class="download-action">
                              <button class="download-btn" data-download-btn type="button">Download</button>
                              <div class="download-state">
                                <div class="download-progress"><span class="download-fill"></span></div>
                                <div class="download-status">
                                  <span class="status-downloading">Downloading&hellip;</span>
                                  <span class="status-done">&#10003; Downloaded</span>
                                </div>
                              </div>
                            </div>
                          </div>
                        </div>

                        <!-- App window: launches once installed -->
                        <div class="app-window">
                          <div class="titlebar">
                            <div class="traffic">
                              <span class="tl tl-red"></span>
                              <span class="tl tl-yellow"></span>
                              <span class="tl tl-green"></span>
                            </div>
                            <div class="titlebar-title">YourQL</div>
                          </div>
                          <div class="app-body">
                            <div class="app-sidebar">
                              <div class="side-item">Discussions</div>
                              <div class="side-item">Dashboards</div>
                              <div class="side-item">Settings</div>
                              <div class="side-item">Account</div>
                              <div class="side-item">About</div>
                            </div>
                            <div class="app-main">
                              <div class="view view-start" data-view="start">
                                <div class="start-title">Get Started</div>
                                <div class="start-sub">Connect a Model and Data Source in Settings</div>
                              </div>
                            </div>
                          </div>
                        </div>

                        <div class="dock">
                          <div class="dock-icon dock-app">
                            <img src="images/yourql-appicon.png" alt="" width="256" height="256">
                          </div>
                          <div class="dock-icon dock-icon-plain"></div>
                        </div>

                        <div class="cursor" data-cursor aria-hidden="true">
                          <svg viewBox="0 0 24 24"><path d="M5 3l0 15 4-4 2.6 5.6L14 18.4 11.4 13H17z"/></svg>
                        </div>
                      </div>
                    </div>
                  </div>
                  <div class="laptop-base"></div>
                </div>
              </div>
            </div>
            <div class="player-scene" data-chapter="2">
    <div class="stage" id="stage2">
                <div class="stage-desc" data-desc aria-hidden="true">
                  <span class="stage-desc-item" data-step="model">Connect a Model</span>
                  <span class="stage-desc-item" data-step="ds">Connect a Data Source</span>
                </div>
                <div class="laptop">
                  <div class="laptop-lid">
                    <div class="laptop-screen">
                      <div class="desktop">
                        <div class="menubar">
                          <div class="menubar-group">
                            <span class="menubar-app">YourQL</span>
                            <span class="menubar-item">File</span>
                            <span class="menubar-item">Edit</span>
                            <span class="menubar-item">View</span>
                            <span class="menubar-item">Help</span>
                          </div>
                          <div class="menubar-group">
                            <span class="menubar-item">100%</span>
                            <span class="menubar-item menubar-clock">9:41 AM</span>
                          </div>
                        </div>

                        <div class="app-window">
                          <div class="titlebar">
                            <div class="traffic">
                              <span class="tl tl-red"></span>
                              <span class="tl tl-yellow"></span>
                              <span class="tl tl-green"></span>
                            </div>
                            <div class="titlebar-title">YourQL</div>
                          </div>
                          <div class="app-body">
                            <div class="app-sidebar">
                              <div class="side-item" data-nav="discussions">Discussions</div>
                              <div class="side-item">Dashboards</div>
                              <div class="side-item" data-nav="settings">Settings</div>
                              <div class="side-item">Account</div>
                              <div class="side-item">About</div>
                            </div>
                            <div class="app-main">
                              <div class="view view-start" data-view="start">
                                <div class="start-title">Get Started</div>
                                <div class="start-sub">Connect a Model and Data Source in Settings</div>
                              </div>
                              <div class="view view-default is-hidden" data-view="default">
                                <div class="app-greeting">Ask a question about your data</div>
                                <div class="chat-scroll">
                                  <div class="bubble" aria-hidden="true"><span></span></div>
                                </div>
                                <div class="ask-box">
                                  <span class="ask-text"></span>
                                  <span class="ask-send" aria-hidden="true">&#8629;</span>
                                </div>
                              </div>
                              <div class="view view-settings is-hidden" data-view="settings">
                                <div class="settings-tabs">
                                  <span class="settings-tab is-active" data-tab="model">Model Configurations</span>
                                  <span class="settings-tab" data-tab="datasource">Data Sources</span>
                                </div>
                                <div class="settings-panel" data-panel="model">
                                  <div class="field-row">
                                    <div class="field">
                                      <span class="field-label">Provider</span>
                                      <span class="input"><span class="input-text">Anthropic</span></span>
                                    </div>
                                    <div class="field">
                                      <span class="field-label">Model</span>
                                      <span class="input"><span class="input-text">claude-sonnet-4.5</span></span>
                                    </div>
                                  </div>
                                  <div class="field">
                                    <span class="field-label">API key</span>
                                    <span class="input" data-input="apiKey">
                                      <span class="input-text" data-api-key></span>
                                    </span>
                                  </div>
                                  <div class="form-actions">
                                    <button class="btn-save" data-save="model" type="button">Save model</button>
                                    <span class="save-ok" data-ok="model">&#10003; Model added</span>
                                  </div>
                                </div>
                                <div class="settings-panel is-hidden" data-panel="datasource">
                                  <div class="field-row">
                                    <div class="field">
                                      <span class="field-label">Type</span>
                                      <span class="input"><span class="input-text">MySQL</span></span>
                                    </div>
                                    <div class="field">
                                      <span class="field-label">Host</span>
                                      <span class="input"><span class="input-text">database_server</span></span>
                                    </div>
                                  </div>
                                  <div class="field-row">
                                    <div class="field">
                                      <span class="field-label">Database</span>
                                      <span class="input"><span class="input-text">store</span></span>
                                    </div>
                                    <div class="field">
                                      <span class="field-label">User</span>
                                      <span class="input"><span class="input-text">read_only_svc_account</span></span>
                                    </div>
                                  </div>
                                  <div class="form-actions">
                                    <button class="btn-save" data-save="ds" type="button">Save connection</button>
                                    <span class="save-ok" data-ok="ds">&#10003; Connected</span>
                                  </div>
                                </div>
                              </div>
                            </div>
                          </div>
                        </div>

                        <div class="dock">
                          <div class="dock-icon" id="dockYourQL1">
                            <img src="images/yourql-appicon.png" alt="" width="256" height="256">
                          </div>
                          <div class="dock-icon dock-icon-plain"></div>
                        </div>

                        <div class="cursor" data-cursor aria-hidden="true">
                          <svg viewBox="0 0 24 24"><path d="M5 3l0 15 4-4 2.6 5.6L14 18.4 11.4 13H17z"/></svg>
                        </div>
                      </div>
                    </div>
                  </div>
                  <div class="laptop-base"></div>
                </div>
              </div>
            </div>
            <div class="player-scene" data-chapter="3">
    <div class="stage" id="stage3">
                <div class="stage-desc" data-desc aria-hidden="true">
                  <span class="stage-desc-item" data-step="ask">Ask a Question</span>
                </div>
                <div class="laptop">
                  <div class="laptop-lid">
                    <div class="laptop-screen">
                      <div class="desktop">
                        <div class="menubar">
                          <div class="menubar-group">
                            <span class="menubar-app">YourQL</span>
                            <span class="menubar-item">File</span>
                            <span class="menubar-item">Edit</span>
                            <span class="menubar-item">View</span>
                            <span class="menubar-item">Help</span>
                          </div>
                          <div class="menubar-group">
                            <span class="menubar-item">100%</span>
                            <span class="menubar-item menubar-clock">9:41 AM</span>
                          </div>
                        </div>

                        <div class="app-window" id="appWindow">
                          <div class="titlebar">
                            <div class="traffic">
                              <span class="tl tl-red"></span>
                              <span class="tl tl-yellow"></span>
                              <span class="tl tl-green"></span>
                            </div>
                            <div class="titlebar-title">YourQL</div>
                          </div>
                          <div class="app-body">
                            <div class="app-sidebar">
                              <div class="side-item active">Discussions</div>
                              <div class="side-item">Dashboards</div>
                              <div class="side-item">Settings</div>
                              <div class="side-item">Account</div>
                              <div class="side-item">About</div>
                            </div>
                            <div class="app-main">
                              <div class="app-greeting" data-greeting>Ask a question about your data</div>
                              <div class="chat-scroll">
                                <div class="bubble" data-bubble aria-hidden="true"><span data-bubble-text></span></div>
                              </div>
                              <div class="ask-box" id="askBox">
                                <span class="ask-text" id="askText"></span>
                                <span class="ask-send" aria-hidden="true">&#8629;</span>
                              </div>
                            </div>
                          </div>
                        </div>

                        <div class="dock">
                          <div class="dock-icon" id="dockYourQL">
                            <img src="images/yourql-appicon.png" alt="" width="256" height="256">
                          </div>
                          <div class="dock-icon dock-icon-plain"></div>
                        </div>

                        <div class="cursor" data-cursor aria-hidden="true">
                          <svg viewBox="0 0 24 24"><path d="M5 3l0 15 4-4 2.6 5.6L14 18.4 11.4 13H17z"/></svg>
                        </div>
                      </div>
                    </div>
                  </div>
                  <div class="laptop-base"></div>
                </div>
              </div>
            </div>
            <div class="player-scene" data-chapter="4">
    <div class="stage" id="stage4">
                <div class="stage-desc" data-desc aria-hidden="true">
                  <span class="stage-desc-item" data-step="schema">Fetch the Schema</span>
                  <span class="stage-desc-item is-small" data-step="bundle">Bundle It With Your Question</span>
                </div>
                <div class="stage-canvas">
                  <div class="laptop">
                    <div class="laptop-lid">
                      <div class="laptop-screen">
                        <div class="desktop">
                          <div class="menubar">
                            <div class="menubar-group">
                              <span class="menubar-app">YourQL</span>
                              <span class="menubar-item">File</span>
                              <span class="menubar-item">Edit</span>
                              <span class="menubar-item">View</span>
                              <span class="menubar-item">Help</span>
                            </div>
                            <div class="menubar-group">
                              <span class="menubar-item">100%</span>
                              <span class="menubar-item menubar-clock">9:41 AM</span>
                            </div>
                          </div>

                          <div class="app-window">
                            <div class="titlebar">
                              <div class="traffic">
                                <span class="tl tl-red"></span>
                                <span class="tl tl-yellow"></span>
                                <span class="tl tl-green"></span>
                              </div>
                              <div class="titlebar-title">YourQL</div>
                            </div>
                            <div class="app-body">
                              <div class="app-sidebar">
                                <div class="side-item active">Discussions</div>
                                <div class="side-item">Dashboards</div>
                                <div class="side-item">Settings</div>
                                <div class="side-item">Account</div>
                                <div class="side-item">About</div>
                              </div>
                              <div class="app-main">
                                <div class="app-greeting">Ask a question about your data</div>
                                <div class="chat-scroll">
                                  <div class="bubble" aria-hidden="true"><span data-bubble-text></span></div>
                                </div>
                                <div class="ask-box">
                                  <span class="ask-text"></span>
                                  <span class="ask-send" aria-hidden="true">&#8629;</span>
                                </div>
                              </div>
                            </div>
                          </div>

                          <div class="dock">
                            <div class="dock-icon">
                              <img src="images/yourql-appicon.png" alt="" width="256" height="256">
                            </div>
                            <div class="dock-icon dock-icon-plain"></div>
                          </div>
                        </div>
                      </div>
                    </div>
                    <div class="laptop-base"></div>
                  </div>

                  <div class="db-connection" aria-hidden="true">
                    <span class="db-packet"></span>
                    <span class="db-packet"></span>
                    <span class="db-packet"></span>
                  </div>

                  <div class="db-server" aria-hidden="true">
                    <div class="db-rack">
                      <div class="db-slot"><span class="db-led"></span></div>
                      <div class="db-slot"><span class="db-led"></span></div>
                      <div class="db-slot"><span class="db-led"></span></div>
                    </div>
                    <div class="db-label">Database Server</div>
                    <div class="db-sub">Store DB &middot; MySQL</div>
                  </div>

                  <div class="db-bundle" aria-hidden="true">
                    <span class="db-bundle-title">Context</span>
                    <span class="db-bundle-row">
                      <span class="db-bundle-chip">Question</span>
                      <span class="db-bundle-op">+</span>
                      <span class="db-bundle-chip">Schema</span>
                      <span class="db-bundle-check">&#10003;</span>
                    </span>
                  </div>
                </div>
              </div>
            </div>
            <div class="player-scene" data-chapter="5">
    <div class="stage" id="stage5">
                <div class="stage-desc" data-desc aria-hidden="true">
                  <span class="stage-desc-item" data-step="send">Send It to the Model</span>
                  <span class="stage-desc-item" data-step="return">Get SQL Back</span>
                </div>
                <div class="stage-canvas">
                  <div class="laptop">
                    <div class="laptop-lid">
                      <div class="laptop-screen">
                        <div class="desktop">
                          <div class="menubar">
                            <div class="menubar-group">
                              <span class="menubar-app">YourQL</span>
                              <span class="menubar-item">File</span>
                              <span class="menubar-item">Edit</span>
                              <span class="menubar-item">View</span>
                              <span class="menubar-item">Help</span>
                            </div>
                            <div class="menubar-group">
                              <span class="menubar-item">100%</span>
                              <span class="menubar-item menubar-clock">9:41 AM</span>
                            </div>
                          </div>

                          <div class="app-window">
                            <div class="titlebar">
                              <div class="traffic">
                                <span class="tl tl-red"></span>
                                <span class="tl tl-yellow"></span>
                                <span class="tl tl-green"></span>
                              </div>
                              <div class="titlebar-title">YourQL</div>
                            </div>
                            <div class="app-body">
                              <div class="app-sidebar">
                                <div class="side-item active">Discussions</div>
                                <div class="side-item">Dashboards</div>
                                <div class="side-item">Settings</div>
                                <div class="side-item">Account</div>
                                <div class="side-item">About</div>
                              </div>
                              <div class="app-main">
                                <div class="app-greeting">Ask a question about your data</div>
                                <div class="chat-scroll">
                                  <div class="bubble" aria-hidden="true"><span data-bubble-text></span></div>
                                </div>
                                <div class="ask-box">
                                  <span class="ask-text"></span>
                                  <span class="ask-send" aria-hidden="true">&#8629;</span>
                                </div>
                              </div>
                            </div>
                          </div>

                          <div class="dock">
                            <div class="dock-icon">
                              <img src="images/yourql-appicon.png" alt="" width="256" height="256">
                            </div>
                            <div class="dock-icon dock-icon-plain"></div>
                          </div>
                        </div>
                      </div>
                    </div>
                    <div class="laptop-base"></div>
                  </div>

                  <div class="model-node" aria-hidden="true">
                    <span class="model-glyph">
                      <svg viewBox="0 0 24 24" aria-hidden="true">
                        <path d="M12 2l1.8 6.2L20 10l-6.2 1.8L12 18l-1.8-6.2L4 10l6.2-1.8z"/>
                      </svg>
                    </span>
                    <span class="model-label">Model</span>
                    <span class="model-sub">LLM</span>
                  </div>

                  <div class="ctx-card" aria-hidden="true">
                    <span class="ctx-card-title">Context</span>
                    <span class="ctx-card-row">
                      <span class="ctx-chip">Question</span>
                      <span class="ctx-op">+</span>
                      <span class="ctx-chip">Schema</span>
                      <span class="ctx-check">&#10003;</span>
                    </span>
                  </div>

                  <div class="sql-layer">
                    <div class="sql-card" aria-hidden="true">
                      <span class="sql-card-title">SQL</span>
                      <span class="sql-card-code">SELECT COUNT(*) FROM orders WHERE shipped_at &gt;= CURRENT_DATE - INTERVAL '1 month'</span>
                    </div>
                  </div>
                </div>
              </div>
            </div>
            <div class="player-scene" data-chapter="6">
    <div class="stage" id="stage6">
                <div class="stage-desc" data-desc aria-hidden="true">
                  <span class="stage-desc-item" data-step="query">Run the SQL</span>
                  <span class="stage-desc-item" data-step="data">Get the Data</span>
                  <span class="stage-desc-item" data-step="answered">Question Answered</span>
                </div>
                <div class="stage-canvas">
                  <div class="db-server" aria-hidden="true">
                    <div class="db-rack">
                      <div class="db-slot"><span class="db-led"></span></div>
                      <div class="db-slot"><span class="db-led"></span></div>
                      <div class="db-slot"><span class="db-led"></span></div>
                    </div>
                    <div class="db-label">Database Server</div>
                    <div class="db-sub">Store DB &middot; MySQL</div>
                  </div>

                  <div class="laptop">
                    <div class="laptop-lid">
                      <div class="laptop-screen">
                        <div class="desktop">
                          <div class="menubar">
                            <div class="menubar-group">
                              <span class="menubar-app">YourQL</span>
                              <span class="menubar-item">File</span>
                              <span class="menubar-item">Edit</span>
                              <span class="menubar-item">View</span>
                              <span class="menubar-item">Help</span>
                            </div>
                            <div class="menubar-group">
                              <span class="menubar-item">100%</span>
                              <span class="menubar-item menubar-clock">9:41 AM</span>
                            </div>
                          </div>

                          <div class="app-window">
                            <div class="titlebar">
                              <div class="traffic">
                                <span class="tl tl-red"></span>
                                <span class="tl tl-yellow"></span>
                                <span class="tl tl-green"></span>
                              </div>
                              <div class="titlebar-title">YourQL</div>
                            </div>
                            <div class="app-body">
                              <div class="app-sidebar">
                                <div class="side-item active">Discussions</div>
                                <div class="side-item">Dashboards</div>
                                <div class="side-item">Settings</div>
                                <div class="side-item">Account</div>
                                <div class="side-item">About</div>
                              </div>
                              <div class="app-main">
                                <div class="app-greeting">Ask a question about your data</div>
                                <div class="chat-scroll">
                                  <div class="bubble" aria-hidden="true"><span data-bubble-text></span></div>
                                  <div class="bubble answer-bubble" aria-hidden="true"><span data-answer-text></span></div>
                                </div>
                                <div class="ask-box">
                                  <span class="ask-text"></span>
                                  <span class="ask-send" aria-hidden="true">&#8629;</span>
                                </div>
                              </div>
                            </div>
                          </div>

                          <div class="dock">
                            <div class="dock-icon">
                              <img src="images/yourql-appicon.png" alt="" width="256" height="256">
                            </div>
                            <div class="dock-icon dock-icon-plain"></div>
                          </div>
                        </div>
                      </div>
                    </div>
                    <div class="laptop-base"></div>
                  </div>

                  <div class="sql-layer">
                    <div class="sql-card" aria-hidden="true">
                      <span class="sql-card-title">SQL</span>
                      <span class="sql-card-code">SELECT COUNT(*) FROM orders WHERE shipped_at &gt;= CURRENT_DATE - INTERVAL '1 month'</span>
                    </div>
                  </div>

                  <div class="data-card" aria-hidden="true">
                    <span class="data-card-title">Result</span>
                    <span class="data-card-value">1,284</span>
                  </div>
                </div>
              </div>
            </div>
          </div>
          <figcaption class="stage-caption player-caption">
            <span class="player-label" id="playerLabel">Chapter 1 &mdash; Download and install YourQL</span>
            <div class="player-controls">
              <button class="stage-replay" id="playerLast" type="button">Last</button>
              <button class="stage-replay" id="playerReplay" type="button">Replay</button>
              <button class="stage-replay" id="playerPause" type="button" aria-pressed="false">Pause</button>
              <button class="stage-replay" id="playerNext" type="button">Next</button>
            </div>
          </figcaption>
        </figure>
      </section>
`;

  // Render the markup into every mount on the page. Idempotent: a mount that
  // already holds the player (e.g. server-injected) is left untouched.
  function render() {
    var mounts = document.querySelectorAll('[data-walkthrough]');
    for (var i = 0; i < mounts.length; i++) {
      if (mounts[i].childElementCount === 0) { mounts[i].innerHTML = TEMPLATE; }
    }
  }

  // ---- Config ------------------------------------------------------------
  // Optional, read from attributes on the [data-walkthrough] mount. With none
  // present the walkthrough behaves exactly as before (all chapters, no intro),
  // so the marketing pages are unaffected. The desktop app opts in, because a
  // user who is already running the app doesn't need the Download/Install step.
  //
  //   data-skip-chapters="1"   drop chapter(s) entirely; the rest renumber
  //   data-welcome="Welcome"   big centered word, holds 3s, fades to begin
  //   data-fade-in-first       ease the opening chapter in (fade + a short hold)
  function readConfig() {
    var cfg = { skip: [], welcome: '', fadeInFirst: false };
    var mount = document.querySelector('[data-walkthrough]');
    if (mount) {
      var raw = (mount.getAttribute('data-skip-chapters') || '').split(',');
      for (var i = 0; i < raw.length; i++) {
        var n = parseInt(raw[i], 10);
        if (!isNaN(n)) { cfg.skip.push(n); }
      }
      cfg.welcome = mount.getAttribute('data-welcome') || '';
      cfg.fadeInFirst = mount.hasAttribute('data-fade-in-first');
    }
    return cfg;
  }

  // ---- Timeline ----------------------------------------------------------
  function boot(cfg) {

      var reduce = window.matchMedia &&
        window.matchMedia('(prefers-reduced-motion: reduce)').matches;

      var PROMPT = 'How many orders shipped last month?';
      var ANSWER = '1,284';
      var CONNECTED = 'Connected to \u201CStore DB\u201D \u00B7 MySQL';
      var UNCONNECTED = 'No model or data source connected';
      var API_KEY = '\u2022\u2022\u2022\u2022\u2022\u2022\u2022\u2022\u2022\u2022\u2022\u2022\u2022\u2022\u2022\u2022';

      // --- Per-stage timeline runner (keeps its own timers, pausable) ---
      function makeRunner(stage) {
        var timers = [];   // pending { fn, remaining, started, id } records
        var paused = false;

        function fire(t) {
          var idx = timers.indexOf(t);
          if (idx >= 0) { timers.splice(idx, 1); }
          t.fn();
        }
        function schedule(fn, ms) {
          var t = { fn: fn, remaining: ms, started: Date.now(), id: null };
          timers.push(t);
          if (!paused) { t.id = setTimeout(function () { fire(t); }, ms); }
        }
        function setPaused(p) {
          if (p === paused) { return paused; }
          paused = p;
          var now = Date.now();
          for (var i = 0; i < timers.length; i++) {
            var t = timers[i];
            if (paused) {
              if (t.id !== null) {
                clearTimeout(t.id);
                t.id = null;
                t.remaining = Math.max(0, t.remaining - (now - t.started));
              }
            } else {
              t.started = now;
              t.id = setTimeout((function (tt) {
                return function () { fire(tt); };
              })(t), t.remaining);
            }
          }
          return paused;
        }

        return {
          stage: stage,
          wait: function (ms) {
            return new Promise(function (res) { schedule(res, ms); });
          },
          timer: function (fn, ms) { schedule(fn, ms); },
          clear: function () {
            for (var i = 0; i < timers.length; i++) {
              if (timers[i].id !== null) { clearTimeout(timers[i].id); }
            }
            timers = [];
          },
          setPaused: setPaused,
          isPaused: function () { return paused; },
          q: function (sel) { return stage.querySelector(sel); },
          qa: function (sel) { return Array.prototype.slice.call(stage.querySelectorAll(sel)); }
        };
      }

      function moveCursor(r, el) {
        var cursor = r.q('[data-cursor]');
        var desktop = r.q('.desktop');
        if (!cursor || !desktop || !el) { return r.wait(250); }
        var d = desktop.getBoundingClientRect();
        var b = el.getBoundingClientRect();
        cursor.style.transform = 'translate(' +
          (b.left - d.left + b.width / 2) + 'px,' +
          (b.top - d.top + b.height / 2) + 'px)';
        return r.wait(560);
      }

      function click(r, el) {
        var cursor = r.q('[data-cursor]');
        if (cursor) { cursor.classList.add('clicking'); }
        if (el) { el.classList.add('pressed'); }
        return r.wait(140).then(function () {
          if (cursor) { cursor.classList.remove('clicking'); }
          if (el) { el.classList.remove('pressed'); }
        });
      }

      function typeInto(r, el, text, speed) {
        return new Promise(function (resolve) {
          var i = 0;
          (function step() {
            if (el) { el.textContent = text.slice(0, i); }
            if (i >= text.length) { resolve(); return; }
            i++;
            r.timer(step, speed);
          })();
        });
      }

      function setDesc(r, step) {
        r.qa('.stage-desc-item').forEach(function (el) {
          el.classList.toggle('is-active', el.getAttribute('data-step') === step);
        });
      }

      // Snap the stage (and its descendants) to the current state without animating.
      function snap(r) {
        var s = r.stage;
        s.classList.add('no-anim');
        void s.offsetWidth;
        s.classList.remove('no-anim');
      }

      // Ease the current scene in from the background, then hold it still for a
      // beat — so a chapter that opens the walkthrough doesn't snap on. The
      // frame is already rendered (reset ran); hiding it in this same turn means
      // the very first paint is blank, then it transitions in.
      function leadIn(r, fadeMs, holdMs) {
        var scene = r.stage.parentNode;
        if (!scene) { return r.wait(fadeMs + holdMs); }
        scene.style.transition = 'none';
        scene.style.opacity = '0';
        void scene.offsetWidth;                       // commit hidden, pre-paint
        return new Promise(function (resolve) {
          requestAnimationFrame(function () {
            scene.style.transition = 'opacity ' + fadeMs + 'ms ease';
            scene.style.opacity = '1';                // fade in
            window.setTimeout(function () {
              scene.style.transition = '';
              scene.style.opacity = '';
              r.wait(holdMs).then(resolve);           // hold a beat (pausable)
            }, fadeMs);
          });
        });
      }

      // ---------- Chapter 1: download and install ----------
      // Cursor hand-offs: each chapter's cursor starts where the previous chapter stopped.
      var handoffCursor = 'translate(0px,0px)';     // Chapter 1 -> Chapter 2
      var handoffCursor2 = 'translate(0px,0px)';    // Chapter 2 -> Chapter 3

      function resetChapter1(r) {
        var s = r.stage;
        s.className = 'stage';
        var cursor = r.q('[data-cursor]');
        if (cursor) { cursor.style.transform = 'translate(0px,0px)'; }
        setDesc(r, null);
        snap(r);
      }

      function playChapter1(r) {
        r.clear();
        resetChapter1(r);
        var s = r.stage;

        if (reduce) {
          s.classList.add('is-on', 'installed', 'window-open');
          setDesc(r, 'local');
          return;
        }

        return (async function () {
          s.classList.add('is-on');                   // screen powers on
          await r.wait(500);
          setDesc(r, 'download');                     // "Download and Install" fades in
          s.classList.add('browser-open');             // download page opens
          await r.wait(650);
          s.classList.add('cursor-on');
          await r.wait(150);

          // Click Download
          var btn = r.q('[data-download-btn]');
          await moveCursor(r, btn);
          await click(r, btn);
          s.classList.add('downloading');              // progress bar fills
          await r.wait(1150);
          s.classList.add('downloaded');               // "Downloaded" check
          await r.wait(520);

          // Browser closes, app installs into the Dock
          s.classList.remove('browser-open');
          await r.wait(320);
          s.classList.add('installed');                // app icon appears in the Dock
          s.classList.add('dock-bounce');              // and bounces
          await r.wait(520);

          // The app launches
          setDesc(r, 'local');                         // "YourQL is a Local Application"
          s.classList.add('window-open');              // window opens
          var ch1Cursor = r.q('[data-cursor]');
          if (ch1Cursor && ch1Cursor.style.transform) { handoffCursor = ch1Cursor.style.transform; }
          await r.wait(1700);                          // hold with the title still up
          setDesc(r, null);                            // title fades out + down
          await r.wait(500);
        })();
      }

      // ---------- Chapter 2: add a model and a data source ----------
      function resetChapter2(r) {
        var s = r.stage;
        s.className = 'stage';
        // Chapter 2 opens on Chapter 1's final frame: the app installed and already open.
        s.classList.add('is-on', 'installed', 'window-open');
        r.qa('.side-item').forEach(function (el) { el.classList.remove('is-active'); });
        r.q('[data-api-key]').textContent = '';
        r.q('[data-view="start"]').classList.remove('is-hidden');
        r.q('[data-view="default"]').classList.add('is-hidden');
        r.q('[data-view="settings"]').classList.add('is-hidden');
        r.qa('.settings-tab').forEach(function (t, i) { t.classList.toggle('is-active', i === 0); });
        r.q('[data-panel="model"]').classList.remove('is-hidden');
        r.q('[data-panel="datasource"]').classList.add('is-hidden');
        r.q('[data-save="model"]').classList.remove('is-saved');
        r.q('[data-save="ds"]').classList.remove('is-saved');
        r.q('[data-ok="model"]').classList.remove('is-shown');
        r.q('[data-ok="ds"]').classList.remove('is-shown');
        var hint = r.q('.app-hint');
        if (hint) { hint.classList.add('app-hint-warn'); hint.textContent = UNCONNECTED; }
        // Pick up the cursor exactly where Chapter 1 left it (no jump across the seam).
        var cursor = r.q('[data-cursor]');
        if (cursor) { cursor.style.transform = handoffCursor; }
        if (!reduce) { s.classList.add('cursor-on'); }
        setDesc(r, null);
        snap(r);
      }

      function playChapter2(r) {
        r.clear();
        resetChapter2(r);
        var s = r.stage;

        if (reduce) {
          r.qa('.side-item').forEach(function (el) { el.classList.remove('is-active'); });
          r.q('[data-nav="discussions"]').classList.add('is-active');
          r.q('[data-view="start"]').classList.add('is-hidden');
          r.q('[data-view="default"]').classList.remove('is-hidden');
          var rh = r.q('.app-hint');
          if (rh) { rh.classList.remove('app-hint-warn'); rh.textContent = CONNECTED; }
          setDesc(r, 'ds');
          return;
        }

        return (async function () {
          // Inside the app this chapter opens the walkthrough (Download/Install
          // was dropped): ease it in, then hold a beat before it starts.
          if (cfg.fadeInFirst) { await leadIn(r, 1200, 500); }
          // The app is already open on the Discussions view (carry-over from Chapter 1)
          // The cursor is already visible at Chapter 1's end position.
          setDesc(r, 'model');                         // "Add a Model" fades in + up
          await r.wait(550);
          await r.wait(200);

          // Open Settings
          var nav = r.q('[data-nav="settings"]');
          await moveCursor(r, nav);
          await click(r, nav);
          r.qa('.side-item').forEach(function (el) { el.classList.remove('is-active'); });
          nav.classList.add('is-active');
          r.q('[data-view="start"]').classList.add('is-hidden');
          r.q('[data-view="default"]').classList.add('is-hidden');
          r.q('[data-view="settings"]').classList.remove('is-hidden');
          await r.wait(480);

          // Enter an API key
          var apiInput = r.q('[data-input="apiKey"]');
          await moveCursor(r, apiInput);
          apiInput.classList.add('is-focused');
          await r.wait(200);
          await typeInto(r, r.q('[data-api-key]'), API_KEY, 55);
          await r.wait(200);
          apiInput.classList.remove('is-focused');
          await r.wait(220);

          // Save the model
          var saveModel = r.q('[data-save="model"]');
          await moveCursor(r, saveModel);
          await click(r, saveModel);
          saveModel.classList.add('is-saved');
          r.q('[data-ok="model"]').classList.add('is-shown');
          await r.wait(950);

          // Switch to the Data Source tab
          var dsTab = r.q('[data-tab="datasource"]');
          await moveCursor(r, dsTab);
          await click(r, dsTab);
          r.qa('.settings-tab').forEach(function (t) { t.classList.remove('is-active'); });
          dsTab.classList.add('is-active');
          r.q('[data-panel="model"]').classList.add('is-hidden');
          r.q('[data-panel="datasource"]').classList.remove('is-hidden');
          setDesc(r, 'ds');
          await r.wait(650);

          // Save the connection
          var saveDs = r.q('[data-save="ds"]');
          await moveCursor(r, saveDs);
          await click(r, saveDs);
          saveDs.classList.add('is-saved');
          r.q('[data-ok="ds"]').classList.add('is-shown');
          await r.wait(700);

          // Close Settings and return to Discussions, now connected
          var back = r.q('[data-nav="discussions"]');
          await moveCursor(r, back);
          await click(r, back);
          r.qa('.side-item').forEach(function (el) { el.classList.remove('is-active'); });
          back.classList.add('is-active');
          r.q('[data-view="start"]').classList.add('is-hidden');
          r.q('[data-view="settings"]').classList.add('is-hidden');
          r.q('[data-view="default"]').classList.remove('is-hidden');
          var hint = r.q('.app-hint');
          if (hint) { hint.classList.remove('app-hint-warn'); hint.textContent = CONNECTED; }
          var ch2Cursor = r.q('[data-cursor]');
          if (ch2Cursor && ch2Cursor.style.transform) { handoffCursor2 = ch2Cursor.style.transform; }
          await r.wait(700);
          setDesc(r, null);                            // title fades out + down
          await r.wait(500);
        })();
      }

      // ---------- Chapter 3: open the app and ask a question ----------
      function resetChapter3(r) {
        var s = r.stage;
        s.className = 'stage';
        // Chapter 3 opens on Chapter 2's final frame: the Discussions view, connected.
        s.classList.add('is-on', 'window-open');
        var askText = r.q('#askText');
        if (askText) { askText.textContent = ''; }
        var bubbleText = r.q('[data-bubble-text]');
        if (bubbleText) { bubbleText.textContent = ''; }
        // Pick up the cursor exactly where Chapter 2 left it.
        var cursor = r.q('[data-cursor]');
        if (cursor) { cursor.style.transform = handoffCursor2; }
        if (!reduce) { s.classList.add('cursor-on'); }
        setDesc(r, null);
        snap(r);
      }

      function playChapter3(r) {
        r.clear();
        resetChapter3(r);
        var s = r.stage;
        var askText = r.q('#askText');

        if (reduce) {
          s.classList.add('focused', 'state-enter');
          if (askText) { askText.textContent = ''; }
          r.q('[data-bubble-text]').textContent = PROMPT;
          setDesc(r, 'ask');
          return;
        }

        return (async function () {
          // The app is already open on the Discussions view (carry-over from Chapter 2)
          setDesc(r, 'ask');                           // "Ask a Question" fades in + up
          await r.wait(550);

          // The cursor is already visible at Chapter 2's end — move it to the
          // chat box and click in.
          var askBox = r.q('#askBox');
          await moveCursor(r, askBox);
          await click(r, askBox);
          s.classList.add('focused');                  // prompt focused
          await r.wait(280);

          // The question starts typing — the cursor fades away.
          s.classList.remove('cursor-on');
          await r.wait(260);
          await typeInto(r, askText, PROMPT, 42);      // type the question
          await r.wait(560);
          r.q('[data-bubble-text]').textContent = PROMPT;  // question appears as a bubble
          s.classList.add('state-enter');              // press Enter
          await r.wait(320);                           // let the input text fade out
          if (askText) { askText.textContent = ''; }   // clear the field, ready for a follow-up
          setDesc(r, null);                            // title fades out + down
          await r.wait(500);
        })();
      }

      // ---------- Chapter 4: fetch the schema and bundle it with the question ----------
      function resetChapter4(r) {
        var s = r.stage;
        s.className = 'stage';
        // Chapter 4 opens on Chapter 3's final frame: the question sits in the discussion.
        s.classList.add('is-on', 'window-open', 'focused', 'state-enter');
        var bubbleText = r.q('[data-bubble-text]');
        if (bubbleText) { bubbleText.textContent = PROMPT; }
        setDesc(r, null);
        snap(r);
      }

      function playChapter4(r) {
        r.clear();
        resetChapter4(r);
        var s = r.stage;

        if (reduce) {
          s.classList.add('pulling', 'bundled');
          setDesc(r, 'bundle');
          return;
        }

        return (async function () {
          // Begin where Chapter 3 ends: the question sits in the discussion
          setDesc(r, 'schema');                       // "Fetches Database Schema" fades in + up
          await r.wait(650);

          // Fetch the database schema
          s.classList.add('pulling');                  // laptop shrinks, server + packets appear
          await r.wait(2800);

          // Bundle the schema with the question
          setDesc(r, 'bundle');                        // "Bundles with Question"
          s.classList.add('bundled');                  // packets stop, bundle card appears
          await r.wait(1900);                          // hold with the title still up
          setDesc(r, null);                            // title fades out + down
          await r.wait(500);
        })();
      }

      // ---------- Chapter 5: send the context to a model, return SQL ----------
      function resetChapter5(r) {
        var s = r.stage;
        s.className = 'stage';
        // Chapter 5 opens on Chapter 4's final frame: the bundle of question + schema above the app.
        s.classList.add('is-on', 'window-open', 'focused', 'state-enter');
        var bubbleText = r.q('[data-bubble-text]');
        if (bubbleText) { bubbleText.textContent = PROMPT; }
        setDesc(r, null);
        snap(r);
      }

      function playChapter5(r) {
        r.clear();
        resetChapter5(r);
        var s = r.stage;

        if (reduce) {
          s.classList.add('sending', 'returned');
          setDesc(r, 'return');
          return;
        }

        return (async function () {
          // Begin where Chapter 4 ends: the context bundled above the app
          setDesc(r, 'send');                         // "Sends to a Model" fades in + up
          await r.wait(900);

          // Send the bundled context to the model
          s.classList.add('sending');                  // context flies to the model, model pulses
          await r.wait(2600);

          // The model returns SQL, shown above the app
          setDesc(r, 'return');                        // "SQL is Returned"
          s.classList.add('returned');                 // the SQL card flies back above the app
          await r.wait(2200);                          // hold with the title still up
          setDesc(r, null);                            // title fades out + down
          await r.wait(500);
        })();
      }

      // ---------- Chapter 6: run the SQL against the database, return the data ----------
      function resetChapter6(r) {
        var s = r.stage;
        s.className = 'stage';
        // Chapter 6 opens on Chapter 5's final frame: the SQL sits above the app.
        s.classList.add('is-on', 'window-open', 'focused', 'state-enter');
        var bubbleText = r.q('[data-bubble-text]');
        if (bubbleText) { bubbleText.textContent = PROMPT; }
        var answerText = r.q('[data-answer-text]');
        if (answerText) { answerText.textContent = ''; }
        setDesc(r, null);
        snap(r);
      }

      function playChapter6(r) {
        r.clear();
        resetChapter6(r);
        var s = r.stage;
        var answerText = r.q('[data-answer-text]');

        if (reduce) {
          s.classList.add('to-db', 'returned', 'grown');
          if (answerText) { answerText.textContent = ANSWER; }
          setDesc(r, 'answered');
          return;
        }

        return (async function () {
          // Begin where Chapter 5 ends: the SQL sits above the app
          setDesc(r, 'query');                        // "Run the SQL" fades in + up
          await r.wait(900);

          // Send the SQL to the database
          s.classList.add('to-db');                    // db server slides in, SQL flies over
          await r.wait(2400);

          // The database runs the query and returns the data
          setDesc(r, 'data');                          // "Get the Data"
          s.classList.add('returned');                 // the result floats home
          if (answerText) { answerText.textContent = ANSWER; }
          await r.wait(2600);

          // The app grows back to full size to show the answer
          s.classList.add('grown');                    // laptop enlarges, db server fades away
          await r.wait(900);
          setDesc(r, 'answered');                      // "Question Answered" fades in + up and stays
        })();
      }

      // ---------- Player: the chapters as one continuous walkthrough ----------
      // Chapters are numbered by their *visible* order, so dropping one (e.g.
      // Download/Install inside the app) renumbers the rest automatically.
      var CHAPTER_DEFS = [
        { n: 1, play: playChapter1, title: 'Download, install, and run YourQL locally' },
        { n: 2, play: playChapter2, title: 'Connect a model and a data source' },
        { n: 3, play: playChapter3, title: 'Ask your first question' },
        { n: 4, play: playChapter4, title: 'Fetch the schema and bundle it with your question' },
        { n: 5, play: playChapter5, title: 'Send it to the model and get SQL back' },
        { n: 6, play: playChapter6, title: 'Run the SQL and get your answer' }
      ];

      var allScenes = Array.prototype.slice.call(document.querySelectorAll('.player-scene'));
      var sceneByNumber = {};
      allScenes.forEach(function (el) {
        sceneByNumber[parseInt(el.getAttribute('data-chapter'), 10)] = el;
      });

      var activeDefs = CHAPTER_DEFS.filter(function (d) {
        return cfg.skip.indexOf(d.n) < 0;
      });

      // Remove skipped scenes from the DOM so they never render or take space.
      allScenes.forEach(function (el) {
        if (cfg.skip.indexOf(parseInt(el.getAttribute('data-chapter'), 10)) >= 0 && el.parentNode) {
          el.parentNode.removeChild(el);
        }
      });

      var CHAPTERS = activeDefs.map(function (d, idx) {
        return { play: d.play, label: 'Chapter ' + (idx + 1) + ' \u2014 ' + d.title };
      });

      var playerScenes = activeDefs.map(function (d) { return sceneByNumber[d.n]; });
      var playerLabel = document.getElementById('playerLabel');
      var playerRunners = playerScenes.map(function (scene) {
        return makeRunner(scene.querySelector('.stage'));
      });
      // Seed the caption with the first visible chapter (correct even before the
      // player starts, and while any welcome pre-roll is on screen).
      if (playerLabel && CHAPTERS.length) { playerLabel.textContent = CHAPTERS[0].label; }
      var lastBtn = document.getElementById('playerLast');
      var replayBtn = document.getElementById('playerReplay');
      var nextBtn = document.getElementById('playerNext');
      var pauseBtn = document.getElementById('playerPause');
      var currentIndex = 0;
      var runToken = 0;
      var started = false;
      var isPaused = false;
      var isFinished = false;   // true once the walkthrough has run to the end

      function updatePauseBtn() {
        if (!pauseBtn) { return; }
        pauseBtn.textContent = isPaused ? 'Play' : 'Pause';
        pauseBtn.setAttribute('aria-pressed', isPaused ? 'true' : 'false');
      }

      // Freeze/continue any CSS transitions & keyframe animations in flight.
      function pauseCss() {
        if (!document.getAnimations) { return; }
        document.getAnimations().forEach(function (a) {
          if (a.playState === 'running') { a.pause(); }
        });
      }
      function resumeCss() {
        if (!document.getAnimations) { return; }
        document.getAnimations().forEach(function (a) {
          if (a.playState === 'paused') { a.play(); }
        });
      }

      function setPaused(p) {
        p = !!p;
        if (p === isPaused) { return; }
        isPaused = p;
        var r = playerRunners[currentIndex];
        if (r && r.setPaused) { r.setPaused(p); }
        if (p) { pauseCss(); } else { resumeCss(); }
        updatePauseBtn();
      }

      // Resume everything before any control jumps the timeline.
      function clearPause() {
        if (!isPaused) { return; }
        isPaused = false;
        for (var k = 0; k < playerRunners.length; k++) {
          if (playerRunners[k].setPaused) { playerRunners[k].setPaused(false); }
        }
        resumeCss();
        updatePauseBtn();
      }

      // Reflect the state in the controls: Last disables on the first chapter;
      // once the walkthrough has run to the end, Pause greys out and Next turns
      // into a "Restart" that replays from the beginning.
      function syncControls() {
        if (lastBtn) { lastBtn.disabled = currentIndex === 0; }
        if (nextBtn) {
          if (isFinished) {
            nextBtn.textContent = 'Restart';
            nextBtn.disabled = false;
          } else {
            nextBtn.textContent = 'Next';
            nextBtn.disabled = currentIndex === CHAPTERS.length - 1;
          }
        }
        if (pauseBtn) { pauseBtn.disabled = isFinished; }
      }

      function showIndex(i) {
        for (var k = 0; k < playerScenes.length; k++) {
          playerScenes[k].classList.toggle('is-current', k === i);
        }
        if (playerLabel) { playerLabel.textContent = CHAPTERS[i].label; }
        syncControls();
      }

      function playIndex(i) {
        if (!CHAPTERS.length) { return; }
        if (i < 0) { i = 0; }
        if (i > CHAPTERS.length - 1) { i = CHAPTERS.length - 1; }
        clearPause();
        currentIndex = i;
        isFinished = false;
        runToken++;
        var token = runToken;
        for (var k = 0; k < playerRunners.length; k++) { playerRunners[k].clear(); }
        showIndex(i);
        var done = CHAPTERS[i].play(playerRunners[i]);   // resets and plays the chapter
        Promise.resolve(done).then(function () {
          if (token !== runToken) { return; }            // a control took over
          if (i >= CHAPTERS.length - 1) {                // last chapter: finished
            isFinished = true;
            syncControls();
            return;
          }
          if (reduce) { return; }                        // reduced motion: stay put
          playerRunners[i].timer(function () {
            if (token === runToken) { playIndex(i + 1); }
          }, 0);
        });
      }

      if (lastBtn) { lastBtn.addEventListener('click', function () { playIndex(currentIndex - 1); }); }
      if (replayBtn) { replayBtn.addEventListener('click', function () { playIndex(currentIndex); }); }
      if (nextBtn) { nextBtn.addEventListener('click', function () {
        if (isFinished) { playIndex(0); } else { playIndex(currentIndex + 1); }
      }); }
      if (pauseBtn) { pauseBtn.addEventListener('click', function () { setPaused(!isPaused); }); }
      updatePauseBtn();

      var playerStage = document.getElementById('playerStage');

      // Optional intro: a big centered word that holds for 3s, then fades
      // away to reveal the first chapter. Only when the mount asks for it.
      function runWelcome(done) {
        var overlay = document.querySelector('[data-welcome-overlay]');
        if (!cfg.welcome || !overlay) { done(); return; }
        var textEl = overlay.querySelector('[data-welcome-text]');
        if (textEl) { textEl.textContent = cfg.welcome; }
        // Hold a blank beat, then the word fades in and holds.
        window.setTimeout(function () {
          overlay.classList.add('is-shown');           // fades in + holds
          window.setTimeout(function () {
            overlay.classList.remove('is-shown');      // fades out (CSS transition)
            window.setTimeout(done, 900);              // let the fade finish first
          }, 3000);
        }, 500);
      }

      var playerStart = function () {
        if (started) { return; }
        started = true;
        runWelcome(function () { playIndex(0); });
      };
      if (playerStage && 'IntersectionObserver' in window) {
        var pio = new IntersectionObserver(function (entries) {
          for (var i = 0; i < entries.length; i++) {
            if (entries[i].isIntersecting) { playerStart(); pio.disconnect(); break; }
          }
        }, { threshold: 0.3 });
        pio.observe(playerStage);
      } else {
        playerStart();
      }
  }

  // Render the markup first, then wire up the timeline. Runs once the DOM is
  // ready so the include works at the end of <body> or earlier with `defer`.
  function start() {
    var cfg = readConfig();
    render();
    boot(cfg);
  }
  if (document.readyState === 'loading') {
    document.addEventListener('DOMContentLoaded', start);
  } else {
    start();
  }
})();
