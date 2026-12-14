using System;
using System.Collections.Generic;
using System.Diagnostics;
using System.IO;
using System.Linq;
using System.Reflection;
using System.Security.Cryptography;
using System.Text;
using Microsoft.Win32;

namespace Yueli.AEMCP
{
    // The manager owns a single AEGP in each AE installation. The MCP server
    // and the user's project and script files do not belong to any one host.
    internal sealed class Plugin
    {
        private const string FileName = "YueliAEMCP.aex";
        private static readonly byte[] Payload = ReadPayload();
        private static readonly string Expected = Hash(Payload);
        internal readonly string Exe, Name, Support;
        internal readonly bool Tested;
        private readonly string directory, target, previous, backups;
        private string installed, bridge;
        internal bool Running { get; private set; }
        internal string Problem { get; private set; }
        internal bool Present { get { return installed != null; } }
        internal bool Current { get { return Problem == null && installed == Expected && bridge == null; } }
        internal string Status
        {
            get
            {
                if (Problem != null) return "无法检查";
                if (bridge != null) return "需迁移";
                if (!Present) return "未安装";
                return Current ? "已安装" : "需更新";
            }
        }

        internal static IEnumerable<string> FindHosts()
        {
            var files = new HashSet<string>(StringComparer.OrdinalIgnoreCase);
            foreach (var hive in new[] { RegistryHive.LocalMachine, RegistryHive.CurrentUser })
            foreach (var view in new[] { RegistryView.Registry64, RegistryView.Registry32 })
            using (var root = RegistryKey.OpenBaseKey(hive, view))
            using (var ae = root.OpenSubKey(@"SOFTWARE\Adobe\After Effects"))
            {
                if (ae == null) continue;
                foreach (var child in ae.GetSubKeyNames())
                using (var key = ae.OpenSubKey(child))
                {
                    var location = key == null ? null : key.GetValue("InstallPath") as string;
                    if (String.IsNullOrWhiteSpace(location) || !Path.IsPathRooted(location)) continue;
                    var file = Path.Combine(location, "AfterFX.exe");
                    if (File.Exists(file)) files.Add(Path.GetFullPath(file));
                }
            }
            return files;
        }

        internal Plugin(string file)
        {
            Exe = Path.GetFullPath(file);
            if (!String.Equals(Path.GetFileName(Exe), "AfterFX.exe", StringComparison.OrdinalIgnoreCase) || !File.Exists(Exe))
                throw new IOException("请选择 After Effects 安装目录里的 AfterFX.exe。");
            CheckPath(Exe);
            var info = FileVersionInfo.GetVersionInfo(Exe);
            if (!String.Equals(info.OriginalFilename, "AfterFX.exe", StringComparison.OrdinalIgnoreCase) ||
                String.IsNullOrEmpty(info.ProductName) || info.ProductName.IndexOf("After Effects", StringComparison.OrdinalIgnoreCase) < 0)
                throw new IOException("所选文件不是 After Effects 主程序。");
            Name = info.ProductName.Replace("Adobe ", "");
            Tested = new[] { 17, 18, 22, 23, 24, 25 }.Contains(info.FileMajorPart);
            Support = Path.GetDirectoryName(Exe);
            var plugins = Path.Combine(Support, "Plug-ins");
            directory = Path.Combine(plugins, "YueliAEMCP");
            target = Path.Combine(directory, FileName);
            previous = Path.Combine(plugins, "YomiFX", "YomiFXBridge.aex");
            backups = Path.Combine(Support, "Yueli-AE-MCP-Backups");
            Read();
        }

        private static byte[] ReadPayload()
        {
            using (var source = Assembly.GetExecutingAssembly().GetManifestResourceStream(FileName))
            using (var bytes = new MemoryStream())
            {
                source.CopyTo(bytes);
                return bytes.ToArray();
            }
        }

        private static string Hash(byte[] bytes)
        {
            using (var sha = SHA256.Create()) return Convert.ToBase64String(sha.ComputeHash(bytes));
        }

        // Inspect every existing ancestor before accessing a plugin or backup.
        private static void CheckPath(string path)
        {
            for (var part = path; part != null; part = Path.GetDirectoryName(part))
            {
                try
                {
                    if ((File.GetAttributes(part) & FileAttributes.ReparsePoint) != 0)
                        throw new IOException("路径包含文件或目录链接，请检查 " + part);
                }
                catch (FileNotFoundException) { }
                catch (DirectoryNotFoundException) { }
            }
        }

        private bool IsRunning()
        {
            foreach (var process in Process.GetProcessesByName("AfterFX"))
            using (process)
            {
                try
                {
                    if (!process.HasExited && String.Equals(process.MainModule.FileName, Exe, StringComparison.OrdinalIgnoreCase))
                        return true;
                }
                catch (InvalidOperationException) { if (!process.HasExited) throw; }
            }
            return false;
        }

        internal void Read()
        {
            Problem = installed = bridge = null;
            Running = false;
            try
            {
                CheckPath(Exe);
                CheckPath(target);
                CheckPath(previous);
                CheckPath(backups);
                if (!File.Exists(Exe) || !Directory.Exists(Path.Combine(Support, "Plug-ins")))
                    throw new IOException("找不到 AfterFX.exe 或 Plug-ins，请检查 AE 安装目录。");
                Running = IsRunning();
                if (File.Exists(target)) installed = Identify(target, "Yueli AE MCP");
                if (File.Exists(previous)) bridge = Identify(previous, "YomiFX Bridge");
            }
            catch (Exception ex) { Problem = Explain(ex); }
        }

        private static string Identify(string path, string title)
        {
            var unknown = new IOException("同名文件无法识别，未改动。请检查 " + path);
            if (new FileInfo(path).Length > 64 * 1024 * 1024) throw unknown;
            var bytes = File.ReadAllBytes(path);
            var hash = Hash(bytes);
            if (hash == Expected && title == "Yueli AE MCP") return hash;
            var content = Encoding.ASCII.GetString(bytes);
            if (!content.StartsWith("MZ", StringComparison.Ordinal) || !content.Contains(Path.GetFileName(path)) ||
                !content.Contains(title) || !content.Contains("EntryPointFunc")) throw unknown;
            return hash;
        }

        internal bool Eligible(bool uninstall)
        {
            return Problem == null && !Running && (uninstall ? Present : !Current);
        }

        internal static string Explain(Exception ex)
        {
            if (ex is UnauthorizedAccessException)
                return "没有目录写入权限，请以管理员身份运行 AE MCP 管理。";
            return ex.Message;
        }

        internal string Apply(bool uninstall)
        {
            string prior = installed, oldBridge = bridge;
            Read();
            if (Problem != null) throw new IOException(Problem);
            if (Running) throw new IOException("请先保存工程并关闭此版本的 AE，再刷新。");
            if (prior != installed || oldBridge != bridge)
                throw new IOException("插件已被其他程序更改，请刷新后重新选择。");
            if (!Eligible(uninstall)) return uninstall ? "未安装" : "已是当前版本";
            if (uninstall)
            {
                File.Delete(target);
                if (!Directory.EnumerateFileSystemEntries(directory).Any()) Directory.Delete(directory, false);
            }
            else Install();
            Read();
            if (Problem != null || (uninstall ? Present : !Current))
                throw new IOException(Problem ?? "插件状态未更新，请检查目录权限并刷新。");
            if (uninstall) return "已卸载";
            if (oldBridge != null) return "已迁移并备份";
            return prior == null ? "安装成功" : "已更新并备份";
        }

        private void Install()
        {
            var id = Guid.NewGuid().ToString("N");
            var backup = Path.Combine(backups, id);
            var oldBridge = Path.Combine(backup, "YomiFXBridge.aex");
            var stage = Path.Combine(directory, id + ".tmp");
            Directory.CreateDirectory(directory);
            if (Present || bridge != null) Directory.CreateDirectory(backup);
            try
            {
                if (installed != Expected)
                {
                    using (var stream = new FileStream(stage, FileMode.CreateNew, FileAccess.Write))
                        stream.Write(Payload, 0, Payload.Length);
                    if (Hash(File.ReadAllBytes(stage)) != Expected) throw new IOException("写入的插件不完整，请检查可用空间。");
                }
                if (bridge != null) File.Move(previous, oldBridge);
                try
                {
                    if (!Present) File.Move(stage, target);
                    else if (installed != Expected) File.Replace(stage, target, Path.Combine(backup, FileName));
                }
                catch
                {
                    if (bridge != null) File.Move(oldBridge, previous);
                    throw;
                }
            }
            finally { if (File.Exists(stage)) File.Delete(stage); }
        }
    }
}
