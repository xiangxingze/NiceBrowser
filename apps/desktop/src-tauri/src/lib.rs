use keyring::Entry;
use rand::RngCore;
use serde::Serialize;
use std::net::{TcpListener, TcpStream};
use std::path::PathBuf;
use std::sync::Mutex;
use std::time::{Duration, Instant};
use tauri::menu::{Menu, MenuItem};
use tauri::tray::{MouseButton, TrayIconBuilder, TrayIconEvent};
use tauri::{AppHandle, Manager, RunEvent, State};
use tauri_plugin_dialog::DialogExt;
use tauri_plugin_opener::OpenerExt;
use tauri_plugin_shell::process::CommandChild;
use tauri_plugin_shell::ShellExt;

const KEYCHAIN_SERVICE: &str = "com.nicebrowser.desktop";
const KEYCHAIN_ACCOUNT: &str = "master-encryption-key";

#[derive(Clone, Serialize)]
struct AgentEndpoint {
    base_url: String,
    token: String,
}

struct ShellState {
    endpoint: AgentEndpoint,
    data_dir: PathBuf,
    sidecar_child: Mutex<Option<CommandChild>>,
}

#[tauri::command]
fn get_agent_endpoint(state: State<ShellState>) -> AgentEndpoint {
    state.endpoint.clone()
}

#[tauri::command]
fn get_data_dir(state: State<ShellState>) -> String {
    state.data_dir.to_string_lossy().to_string()
}

#[tauri::command]
fn open_data_dir(app: AppHandle, state: State<ShellState>) -> Result<(), String> {
    app.opener()
        .open_path(state.data_dir.to_string_lossy().to_string(), None::<&str>)
        .map_err(|e| e.to_string())
}

#[tauri::command]
async fn pick_archive_file(app: AppHandle) -> Result<Option<String>, String> {
    let picked = app
        .dialog()
        .file()
        .add_filter("Kernel Archive", &["zip", "gz", "tgz"])
        .blocking_pick_file();
    Ok(picked.map(|p| p.to_string()))
}

fn generate_random_hex(byte_len: usize) -> String {
    let mut bytes = vec![0u8; byte_len];
    rand::thread_rng().fill_bytes(&mut bytes);
    bytes.iter().map(|b| format!("{:02x}", b)).collect()
}

fn pick_free_port() -> Result<u16, String> {
    let listener = TcpListener::bind("127.0.0.1:0").map_err(|e| e.to_string())?;
    let port = listener.local_addr().map_err(|e| e.to_string())?.port();
    Ok(port)
}

fn wait_for_port_ready(addr: &str, timeout: Duration) {
    let deadline = Instant::now() + timeout;
    while Instant::now() < deadline {
        if TcpStream::connect(addr).is_ok() {
            return;
        }
        std::thread::sleep(Duration::from_millis(80));
    }
}

fn get_or_init_master_key() -> Result<String, String> {
    let entry = Entry::new(KEYCHAIN_SERVICE, KEYCHAIN_ACCOUNT).map_err(|e| e.to_string())?;
    match entry.get_password() {
        Ok(existing) if !existing.is_empty() => Ok(existing),
        _ => {
            let fresh = generate_random_hex(32);
            entry.set_password(&fresh).map_err(|e| e.to_string())?;
            Ok(fresh)
        }
    }
}

fn setup_tray(app: &AppHandle) -> tauri::Result<()> {
    let show_item = MenuItem::with_id(app, "show", "显示主窗口", true, None::<&str>)?;
    let quit_item = MenuItem::with_id(app, "quit", "退出并清理所有环境", true, None::<&str>)?;
    let menu = Menu::with_items(app, &[&show_item, &quit_item])?;

    let mut builder = TrayIconBuilder::new()
        .menu(&menu)
        .on_menu_event(|app, event| match event.id.as_ref() {
            "show" => {
                if let Some(win) = app.get_webview_window("main") {
                    let _ = win.show();
                    let _ = win.set_focus();
                }
            }
            "quit" => {
                app.exit(0);
            }
            _ => {}
        })
        .on_tray_icon_event(|tray, event| {
            if let TrayIconEvent::Click {
                button: MouseButton::Left,
                ..
            } = event
            {
                if let Some(win) = tray.app_handle().get_webview_window("main") {
                    let _ = win.show();
                    let _ = win.set_focus();
                }
            }
        });

    if let Some(icon) = app.default_window_icon() {
        builder = builder.icon(icon.clone());
    }
    builder.build(app)?;
    Ok(())
}

pub fn run() {
    let port = pick_free_port().unwrap_or(17890);
    let token = generate_random_hex(32);
    let base_url = format!("http://127.0.0.1:{}", port);

    let app = tauri::Builder::default()
        .plugin(tauri_plugin_shell::init())
        .plugin(tauri_plugin_dialog::init())
        .plugin(tauri_plugin_opener::init())
        .setup(move |app| {
            let data_dir = app
                .path()
                .app_data_dir()
                .unwrap_or_else(|_| PathBuf::from("./data/v2"));
            std::fs::create_dir_all(&data_dir)?;

            let master_key = get_or_init_master_key().unwrap_or_else(|_| token.clone());
            let listen_addr = format!("127.0.0.1:{}", port);

            let sidecar_cmd = app
                .shell()
                .sidecar("nicebrowser-agent")?
                .args([
                    "--listen",
                    &listen_addr,
                    "--token",
                    &token,
                    "--data-dir",
                    &data_dir.to_string_lossy(),
                ])
                .env("NB_MASTER_KEY", &master_key);

            let (_rx, child) = sidecar_cmd.spawn()?;
            wait_for_port_ready(&listen_addr, Duration::from_secs(5));

            app.manage(ShellState {
                endpoint: AgentEndpoint {
                    base_url: base_url.clone(),
                    token: token.clone(),
                },
                data_dir,
                sidecar_child: Mutex::new(Some(child)),
            });

            let _ = setup_tray(app.handle());
            Ok(())
        })
        .invoke_handler(tauri::generate_handler![
            get_agent_endpoint,
            get_data_dir,
            open_data_dir,
            pick_archive_file
        ])
        .build(tauri::generate_context!())
        .expect("failed to build NiceBrowser desktop shell");

    app.run(|app_handle, event| {
        if let RunEvent::ExitRequested { .. } | RunEvent::Exit = event {
            if let Some(state) = app_handle.try_state::<ShellState>() {
                if let Ok(mut guard) = state.sidecar_child.lock() {
                    if let Some(child) = guard.take() {
                        let _ = child.kill();
                    }
                }
            }
        }
    });
}
