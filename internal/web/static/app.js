// Javascript Engine - Inbox Theater Portal

document.addEventListener("DOMContentLoaded", () => {
    let token = localStorage.getItem("auth_token") || "";
    let userProfile = null;

    // UI Nodes
    const authPanel = document.getElementById("auth-panel");
    const profileEmail = document.getElementById("profile-email");
    const profileRole = document.getElementById("profile-role");
    const navAdmin = document.getElementById("nav-admin");
    const btnLogout = document.getElementById("btn-logout");

    // Initialize Sidebar Navigation tabs
    const navItems = document.querySelectorAll(".nav-item");
    const tabPanels = document.querySelectorAll(".tab-panel");
    const pageTitle = document.getElementById("page-title");

    navItems.forEach(item => {
        item.addEventListener("click", (e) => {
            e.preventDefault();
            const targetId = item.getAttribute("href").replace("#", "");
            
            navItems.forEach(n => n.classList.remove("active"));
            item.classList.add("active");

            tabPanels.forEach(p => {
                p.classList.remove("active");
                if (p.getAttribute("id") === `panel-${targetId}`) {
                    p.classList.add("active");
                }
            });

            // Adjust Header Title
            switch (targetId) {
                case "account": pageTitle.innerText = "Account & Security"; break;
                case "config": pageTitle.innerText = "Mail Connection Setup"; break;
                case "rules": pageTitle.innerText = "Intelligent Workflows"; break;
                case "admin": pageTitle.innerText = "Operational Control Panel"; break;
            }
        });
    });

    // --- Authentication Flow ---
    const formLogin = document.getElementById("form-login");
    const loginError = document.getElementById("login-error");

    formLogin.addEventListener("submit", async (e) => {
        e.preventDefault();
        const email = document.getElementById("login-email").value;
        const password = document.getElementById("login-password").value;

        if (loginError) {
            loginError.classList.add("hidden");
            loginError.innerText = "";
        }

        try {
            const resp = await fetch("/api/v1/auth/login", {
                method: "POST",
                headers: { "Content-Type": "application/json" },
                body: JSON.stringify({ email, password })
            });

            if (!resp.ok) {
                const text = await resp.text();
                let detail = "Invalid username or password.";
                if (resp.status === 401) {
                    if (text.includes("user not found")) {
                        detail = `Authentication Failed: The user <strong>${escapeHTML(email)}</strong> does not exist in the database. Please verify the email spelling.`;
                    } else if (text.includes("invalid password")) {
                        detail = "Authentication Failed: Incorrect password provided. Please double-check your credentials.";
                    } else {
                        detail = `Authentication Failed: ${escapeHTML(text)}`;
                    }
                } else {
                    detail = `Server Error: Received status code ${resp.status} from backend. Description: ${escapeHTML(text)}`;
                }
                throw new Error(detail);
            }

            const data = await resp.json();
            token = data.token;
            localStorage.setItem("auth_token", token);
            succeedAuth();
        } catch (err) {
            console.error(err);
            if (loginError) {
                loginError.innerHTML = err.message.startsWith("Authentication Failed") || err.message.startsWith("Server Error") 
                    ? err.message 
                    : `Network Error: Could not establish connectivity with the server. Ensure the Go backend is running and healthy. Details: ${escapeHTML(err.message)}`;
                loginError.classList.remove("hidden");
            } else {
                alert(err.message);
            }
        }
    });

    btnLogout.addEventListener("click", () => {
        localStorage.removeItem("auth_token");
        token = "";
        userProfile = null;
        profileEmail.innerText = "loading...";
        profileRole.innerText = "User";
        navAdmin.classList.add("hidden");
        authPanel.classList.remove("hidden");
        document.getElementById("form-login").reset();
    });

    async function succeedAuth() {
        authPanel.classList.add("hidden");
        await fetchProfile();
        loadConfigurationGuide();
        loadDeveloperKeys();
        loadRulesets();
        
        if (userProfile && userProfile.role === "admin") {
            navAdmin.classList.remove("hidden");
            loadAdminStats();
            loadAdminSettings();
        }
    }

    async function fetchProfile() {
        try {
            const resp = await fetch("/api/v1/user/profile", {
                headers: { "Authorization": `Bearer ${token}` }
            });
            if (!resp.ok) throw new Error("Session expired");
            userProfile = await resp.json();
            profileEmail.innerText = userProfile.email;
            profileRole.innerText = userProfile.role;
        } catch (err) {
            btnLogout.click();
        }
    }

    // --- Configuration Guide Details ---
    function loadConfigurationGuide() {
        const hostname = window.location.hostname;
        document.getElementById("config-host-in").innerText = hostname;
        document.getElementById("config-host-out").innerText = hostname;
        document.getElementById("config-username").innerText = userProfile ? userProfile.email : "user@domain.com";
        document.getElementById("config-username-smtp").innerText = userProfile ? userProfile.email : "user@domain.com";
    }

    // --- Developer Keys ---
    const btnCreateKey = document.getElementById("btn-create-key");
    const apiKeysContainer = document.getElementById("api-keys-container");

    btnCreateKey.addEventListener("click", async () => {
        const name = prompt("Enter a label for this API Key (e.g. CLI Uploader):");
        if (!name) return;

        try {
            const resp = await fetch("/api/v1/user/api-keys", {
                method: "POST",
                headers: { 
                    "Authorization": `Bearer ${token}`,
                    "Content-Type": "application/json"
                },
                body: JSON.stringify({ name })
            });
            if (!resp.ok) throw new Error("Failed to generate key");
            const data = await resp.json();
            
            // Pop alert displaying the plaintext key ONCE (it is securely hashed on the server)
            alert(`API Key generated! Copy this key immediately as it will never be displayed again:\n\n${data.plaintext_key}`);
            loadDeveloperKeys();
        } catch (err) {
            alert(err.message);
        }
    });

    async function loadDeveloperKeys() {
        apiKeysContainer.innerHTML = "";
        try {
            const resp = await fetch("/api/v1/user/api-keys", {
                headers: { "Authorization": `Bearer ${token}` }
            });
            if (!resp.ok) return;
            const keys = (await resp.json()) || [];

            if (keys.length === 0) {
                apiKeysContainer.innerHTML = "<p class='card-desc'>No API keys provisioned yet.</p>";
                return;
            }

            keys.forEach(k => {
                const row = document.createElement("div");
                row.className = "key-row";
                row.innerHTML = `
                    <div class="key-info">
                        <h5>${escapeHTML(k.name)}</h5>
                        <p>Created: ${new Date(k.created_at).toLocaleDateString()}</p>
                    </div>
                    <span class="key-display">sk_mail_••••••••</span>
                    <button class="btn-delete-key" data-id="${k.key_id}">🗑️</button>
                `;
                apiKeysContainer.appendChild(row);
            });

            // Bind delete hooks
            document.querySelectorAll(".btn-delete-key").forEach(btn => {
                btn.addEventListener("click", async () => {
                    const id = btn.getAttribute("data-id");
                    if (!confirm("Are you sure you want to revoke this API Key?")) return;
                    await fetch(`/api/v1/user/api-keys/${id}`, {
                        method: "DELETE",
                        headers: { "Authorization": `Bearer ${token}` }
                    });
                    loadDeveloperKeys();
                });
            });
        } catch (err) {
            console.error("Failed to fetch API keys");
        }
    }

    // --- Rules Engine Manager ---
    const rulesContainer = document.getElementById("rules-container");
    const ruleEditModal = document.getElementById("rule-edit-modal");
    const btnCreateRule = document.getElementById("btn-create-rule");
    const btnCancelRule = document.getElementById("btn-cancel-rule");
    const btnAddCondition = document.getElementById("btn-add-condition");
    const btnAddAction = document.getElementById("btn-add-action");
    const formRule = document.getElementById("form-rule");

    const conditionsContainer = document.getElementById("conditions-container");
    const actionsContainer = document.getElementById("actions-container");

    btnCreateRule.addEventListener("click", () => {
        document.getElementById("rule-modal-title").innerText = "Define Workflow Rule";
        formRule.reset();
        conditionsContainer.innerHTML = "";
        actionsContainer.innerHTML = "";
        addConditionLine();
        addActionLine();
        ruleEditModal.classList.remove("hidden");
    });

    btnCancelRule.addEventListener("click", () => {
        ruleEditModal.classList.add("hidden");
    });

    btnAddCondition.addEventListener("click", () => addConditionLine());
    btnAddAction.addEventListener("click", () => addActionLine());

    function addConditionLine(data = null) {
        const line = document.createElement("div");
        line.className = "rule-builder-line";
        
        line.innerHTML = `
            <select class="cond-field">
                <option value="sender" ${data && data.target_field === 'sender' ? 'selected' : ''}>Sender</option>
                <option value="recipient" ${data && data.target_field === 'recipient' ? 'selected' : ''}>Recipient</option>
                <option value="subject" ${data && data.target_field === 'subject' ? 'selected' : ''}>Subject</option>
                <option value="body" ${data && data.target_field === 'body' ? 'selected' : ''}>Message Body</option>
            </select>
            <select class="cond-op">
                <option value="contains" ${data && data.operator === 'contains' ? 'selected' : ''}>Contains</option>
                <option value="equals" ${data && data.operator === 'equals' ? 'selected' : ''}>Equals</option>
                <option value="starts_with" ${data && data.operator === 'starts_with' ? 'selected' : ''}>Starts With</option>
                <option value="ends_with" ${data && data.operator === 'ends_with' ? 'selected' : ''}>Ends With</option>
                <option value="matches_regex" ${data && data.operator === 'matches_regex' ? 'selected' : ''}>Matches Regex</option>
            </select>
            <input type="text" class="cond-val" required placeholder="e.g. Alert" value="${data ? escapeHTML(data.pattern_value) : ''}">
            <button type="button" class="rule-btn-remove">🗑️</button>
        `;
        conditionsContainer.appendChild(line);

        line.querySelector(".rule-btn-remove").addEventListener("click", () => {
            line.remove();
        });
    }

    function addActionLine(data = null) {
        const line = document.createElement("div");
        line.className = "rule-builder-line";
        
        line.innerHTML = `
            <select class="act-type">
                <option value="move_to_folder" ${data && data.action_type === 'move_to_folder' ? 'selected' : ''}>Move to Folder</option>
                <option value="add_flag" ${data && data.action_type === 'add_flag' ? 'selected' : ''}>Add Flag</option>
                <option value="add_tag" ${data && data.action_type === 'add_tag' ? 'selected' : ''}>Add Tag</option>
                <option value="trigger_webhook" ${data && data.action_type === 'trigger_webhook' ? 'selected' : ''}>Trigger Webhook</option>
                <option value="ai_summary" ${data && data.action_type === 'ai_summary' ? 'selected' : ''}>Generate AI Summary</option>
            </select>
            <div style="grid-column: span 2;">
                <input type="text" class="act-val" required placeholder="Action Parameter" value="${data ? escapeHTML(data.action_value) : ''}">
            </div>
            <button type="button" class="rule-btn-remove">🗑️</button>
        `;
        actionsContainer.appendChild(line);

        line.querySelector(".rule-btn-remove").addEventListener("click", () => {
            line.remove();
        });
    }

    formRule.addEventListener("submit", async (e) => {
        e.preventDefault();
        const name = document.getElementById("rule-name").value;
        const operator = document.getElementById("rule-operator").value;

        // Compile conditions
        const conditions = [];
        document.querySelectorAll("#conditions-container .rule-builder-line").forEach(line => {
            conditions.push({
                target_field: line.querySelector(".cond-field").value,
                operator: line.querySelector(".cond-op").value,
                pattern_value: line.querySelector(".cond-val").value
            });
        });

        // Compile actions
        const actions = [];
        document.querySelectorAll("#actions-container .rule-builder-line").forEach(line => {
            actions.push({
                action_type: line.querySelector(".act-type").value,
                action_value: line.querySelector(".act-val").value
            });
        });

        if (conditions.length === 0 || actions.length === 0) {
            alert("Workflow rules require at least one Condition and one Action.");
            return;
        }

        try {
            const resp = await fetch("/api/v1/rulesets/rules", {
                method: "POST",
                headers: { 
                    "Authorization": `Bearer ${token}`,
                    "Content-Type": "application/json"
                },
                body: JSON.stringify({ name, match_operator: operator, conditions, actions })
            });

            if (!resp.ok) throw new Error("Failed to save workflow rule");
            ruleEditModal.classList.add("hidden");
            loadRulesets();
        } catch (err) {
            alert(err.message);
        }
    });

    async function loadRulesets() {
        rulesContainer.innerHTML = "";
        try {
            const resp = await fetch("/api/v1/rulesets", {
                headers: { "Authorization": `Bearer ${token}` }
            });
            if (!resp.ok) return;
            const rules = (await resp.json()) || [];

            if (rules.length === 0) {
                rulesContainer.innerHTML = "<p class='card-desc'>No rules defined yet. Click '+ Create Rule' to build your first email workflow automation.</p>";
                return;
            }

            rules.forEach(r => {
                const card = document.createElement("div");
                card.className = "rule-card";
                
                // Format summary snippets
                const condStr = r.conditions.map(c => `${c.target_field} ${c.operator} '${c.pattern_value}'`).join(` ${r.match_operator} `);
                const actStr = r.actions.map(a => `${a.action_type}: ${a.action_value}`).join(", ");

                card.innerHTML = `
                    <div class="rule-meta">
                        <h4>⚡ ${escapeHTML(r.name)}</h4>
                        <p><strong>Triggers on:</strong> ${escapeHTML(condStr)}</p>
                        <p style="color: var(--color-neon-blue); margin-top: 0.2rem;"><strong>Executes:</strong> ${escapeHTML(actStr)}</p>
                    </div>
                    <div class="rule-actions-panel">
                        <button class="btn btn-secondary btn-sm btn-delete-rule" data-id="${r.rule_id}">Revoke Rule</button>
                    </div>
                `;
                rulesContainer.appendChild(card);
            });

            document.querySelectorAll(".btn-delete-rule").forEach(btn => {
                btn.addEventListener("click", async () => {
                    const id = btn.getAttribute("data-id");
                    if (!confirm("Are you sure you want to delete this rule?")) return;
                    await fetch(`/api/v1/rulesets/rules/${id}`, {
                        method: "DELETE",
                        headers: { "Authorization": `Bearer ${token}` }
                    });
                    loadRulesets();
                });
            });
        } catch (err) {
            console.error("Failed to fetch rulesets");
        }
    }

    // --- Import / Export Configuration ---
    const btnExport = document.getElementById("btn-export-rules");
    const btnImport = document.getElementById("btn-import-rules");
    const ruleImportModal = document.getElementById("rule-import-modal");
    const btnConfirmImport = document.getElementById("btn-confirm-import");
    const btnCancelImport = document.getElementById("btn-cancel-import");

    btnExport.addEventListener("click", async () => {
        try {
            const resp = await fetch("/api/v1/rulesets", {
                headers: { "Authorization": `Bearer ${token}` }
            });
            if (!resp.ok) throw new Error("Failed to export");
            const data = await resp.json();

            const blob = new Blob([JSON.stringify(data, null, 2)], { type: "application/json" });
            const url = URL.createObjectURL(blob);
            const a = document.createElement("a");
            a.href = url;
            a.download = `inbox-theater-rules-${Date.now()}.json`;
            a.click();
        } catch (err) {
            alert(err.message);
        }
    });

    btnImport.addEventListener("click", () => {
        document.getElementById("import-rules-json").value = "";
        ruleImportModal.classList.remove("hidden");
    });

    btnCancelImport.addEventListener("click", () => {
        ruleImportModal.classList.add("hidden");
    });

    btnConfirmImport.addEventListener("click", async () => {
        const text = document.getElementById("import-rules-json").value;
        if (!text) return;

        try {
            const parsed = JSON.parse(text);
            const resp = await fetch("/api/v1/rulesets/import", {
                method: "POST",
                headers: { 
                    "Authorization": `Bearer ${token}`,
                    "Content-Type": "application/json"
                },
                body: JSON.stringify(parsed)
            });

            if (!resp.ok) throw new Error("Import failed. Make sure rules structure is compatible.");
            alert("Rules imported successfully!");
            ruleImportModal.classList.add("hidden");
            loadRulesets();
        } catch (err) {
            alert(err.message);
        }
    });

    // --- Administrative Stats Panel ---
    async function loadAdminStats() {
        try {
            const resp = await fetch("/api/v1/admin/stats", {
                headers: { "Authorization": `Bearer ${token}` }
            });
            if (!resp.ok) return;
            const stats = await resp.json();

            document.getElementById("stat-users").innerText = stats.users_count;
            document.getElementById("stat-mailboxes").innerText = stats.mailboxes_count;
            
            // Format size beautifully
            const mb = (stats.total_db_size / (1024 * 1024)).toFixed(2);
            document.getElementById("stat-db-size").innerText = `${mb} MB`;
        } catch (err) {
            console.error("Failed to fetch admin stats");
        }
    }

    const formAdminCreateUser = document.getElementById("form-admin-create-user");
    formAdminCreateUser.addEventListener("submit", async (e) => {
        e.preventDefault();
        const email = document.getElementById("admin-email").value;
        const password = document.getElementById("admin-password").value;
        const role = document.getElementById("admin-role").value;

        const msgDiv = document.getElementById("admin-create-message");
        msgDiv.classList.add("hidden");

        try {
            const resp = await fetch("/api/v1/admin/users", {
                method: "POST",
                headers: { 
                    "Authorization": `Bearer ${token}`,
                    "Content-Type": "application/json"
                },
                body: JSON.stringify({ email, password, role })
            });

            if (!resp.ok) throw new Error("Failed to create user. Address might exist.");
            
            msgDiv.className = "alert success";
            msgDiv.innerText = "User account created successfully!";
            msgDiv.classList.remove("hidden");
            formAdminCreateUser.reset();
            loadAdminStats();
        } catch (err) {
            msgDiv.className = "alert error";
            msgDiv.innerText = err.message;
            msgDiv.classList.remove("hidden");
        }
    });

    async function loadAdminSettings() {
        try {
            const resp = await fetch("/api/v1/admin/settings", {
                headers: { "Authorization": `Bearer ${token}` }
            });
            if (!resp.ok) return;
            const settings = await resp.json();
            
            const checkbox = document.getElementById("toggle-self-provision");
            checkbox.checked = settings.allow_self_provisioning === "true";
            
            // Bind toggle change hooks
            checkbox.addEventListener("change", async () => {
                await fetch("/api/v1/admin/settings", {
                    method: "PUT",
                    headers: { 
                        "Authorization": `Bearer ${token}`,
                        "Content-Type": "application/json"
                    },
                    body: JSON.stringify({ 
                        allow_self_provisioning: checkbox.checked ? "true" : "false" 
                    })
                });
            });
        } catch (err) {
            console.error("Failed to load admin settings");
        }
    }

    // --- Change Password ---
    const formPassword = document.getElementById("form-password");
    formPassword.addEventListener("submit", async (e) => {
        e.preventDefault();
        const currentPassword = document.getElementById("pass-current").value;
        const newPassword = document.getElementById("pass-new").value;
        const msgDiv = document.getElementById("password-message");
        msgDiv.classList.add("hidden");

        try {
            const resp = await fetch("/api/v1/user/password", {
                method: "PATCH",
                headers: { 
                    "Authorization": `Bearer ${token}`,
                    "Content-Type": "application/json"
                },
                body: JSON.stringify({ current_password: currentPassword, new_password: newPassword })
            });

            if (!resp.ok) throw new Error("Password change failed. Check current credentials.");
            
            msgDiv.className = "alert success";
            msgDiv.innerText = "Password updated successfully!";
            msgDiv.classList.remove("hidden");
            formPassword.reset();
        } catch (err) {
            msgDiv.className = "alert error";
            msgDiv.innerText = err.message;
            msgDiv.classList.remove("hidden");
        }
    });

    // Helper: HTML escaping to prevent XSS
    function escapeHTML(str) {
        if (!str) return "";
        return str.replace(/[&<>'"]/g, 
            tag => ({
                '&': '&amp;',
                '<': '&lt;',
                '>': '&gt;',
                "'": '&#39;',
                '"': '&quot;'
            }[tag] || tag)
        );
    }

    // Check auth on boot
    if (token) {
        succeedAuth();
    } else {
        authPanel.classList.remove("hidden");
    }
});
