using System;
using System.Collections.Generic;
using System.Drawing;
using System.IO;
using System.Linq;
using System.Windows.Forms;

namespace Yueli.AEMCP
{
    internal sealed class Manager : Form
    {
        private static readonly Color Surface = Color.FromArgb(37, 37, 42);
        private static readonly Color TextColor = Color.FromArgb(245, 245, 247);
        private static readonly Color Muted = Color.FromArgb(183, 183, 192);
        private static readonly Color Accent = Color.FromArgb(187, 164, 251);
        private static readonly Color Selection = Color.FromArgb(62, 53, 81);
        private static readonly Color Danger = Color.FromArgb(255, 144, 148);
        private static readonly Color Success = Color.FromArgb(122, 221, 169);
        private readonly HashSet<string> custom = new HashSet<string>(StringComparer.OrdinalIgnoreCase);
        private readonly DataGridView grid = new DataGridView();
        private readonly Button install, remove, select, apply;
        private readonly Label hint, status;
        private bool uninstall;

        private Button ActionButton(string label, int left, int top, int width, EventHandler click)
        {
            var button = new Button {
                Text = label, Bounds = new Rectangle(left, top, width, 34),
                BackColor = Surface, ForeColor = TextColor, FlatStyle = FlatStyle.Flat,
                Cursor = Cursors.Hand, TabStop = true
            };
            button.FlatAppearance.BorderColor = Color.FromArgb(76, 76, 85);
            button.Paint += delegate(object sender, PaintEventArgs e) {
                if (button.Enabled) return;
                using (var brush = new SolidBrush(Surface))
                    e.Graphics.FillRectangle(brush, Rectangle.Inflate(button.ClientRectangle, -1, -1));
                TextRenderer.DrawText(e.Graphics, button.Text, button.Font, button.ClientRectangle,
                    Muted, TextFormatFlags.HorizontalCenter | TextFormatFlags.VerticalCenter);
            };
            button.Click += click;
            Controls.Add(button);
            return button;
        }

        private Label Caption(string text, int left, int top, int width, int height)
        {
            var label = new Label { Text = text, Bounds = new Rectangle(left, top, width, height),
                TextAlign = ContentAlignment.MiddleLeft, ForeColor = Muted, AutoEllipsis = true };
            Controls.Add(label);
            return label;
        }

        internal Manager()
        {
            SuspendLayout();
            Text = "AE MCP 管理";
            Name = "YueliAEMCPManager";
            StartPosition = FormStartPosition.CenterScreen;
            AutoScaleDimensions = new SizeF(96F, 96F);
            AutoScaleMode = AutoScaleMode.Dpi;
            Font = new Font("Microsoft YaHei UI", 9F);
            ForeColor = TextColor;
            BackColor = Color.FromArgb(26, 26, 30);
            ClientSize = new Size(812, 496);
            MinimumSize = new Size(708, 476);
            var title = Caption("After Effects 插件", 22, 13, 265, 38);
            title.Font = new Font(Font.FontFamily, 14F, FontStyle.Bold);
            title.ForeColor = TextColor;
            var version = Caption("插件版本 " + Application.ProductVersion, 546, 16, 242, 30);
            version.TextAlign = ContentAlignment.MiddleRight;
            version.Anchor = AnchorStyles.Top | AnchorStyles.Right;
            install = ActionButton("安装与更新", 24, 62, 117, delegate { if (uninstall) SetMode(false); });
            remove = ActionButton("卸载插件", 144, 62, 102, delegate { if (!uninstall) SetMode(true); });
            var browse = ActionButton("选择 AfterFX.exe…", 541, 62, 158, Browse);
            var refresh = ActionButton("刷新", 709, 62, 79, delegate { Reload(); });
            browse.Anchor = refresh.Anchor = AnchorStyles.Top | AnchorStyles.Right;
            hint = Caption("", 22, 101, 768, 40);
            hint.Anchor = AnchorStyles.Top | AnchorStyles.Left | AnchorStyles.Right;
            grid.SetBounds(24, 150, 764, 244);
            grid.Anchor = AnchorStyles.Top | AnchorStyles.Left | AnchorStyles.Right | AnchorStyles.Bottom;
            grid.AccessibleName = "After Effects 版本和插件状态";
            grid.MultiSelect = false;
            grid.SelectionMode = DataGridViewSelectionMode.FullRowSelect;
            grid.RowHeadersVisible = false;
            grid.AllowUserToOrderColumns = grid.AllowUserToAddRows = grid.AllowUserToDeleteRows = grid.AllowUserToResizeRows = false;
            grid.AllowUserToResizeColumns = false;
            grid.ReadOnly = true;
            grid.AutoGenerateColumns = false;
            grid.BackgroundColor = grid.GridColor = Color.FromArgb(51, 51, 58);
            grid.BorderStyle = BorderStyle.None;
            grid.CellBorderStyle = DataGridViewCellBorderStyle.SingleHorizontal;
            grid.ColumnHeadersBorderStyle = DataGridViewHeaderBorderStyle.None;
            grid.EnableHeadersVisualStyles = false;
            grid.ColumnHeadersDefaultCellStyle = new DataGridViewCellStyle {
                BackColor = grid.BackgroundColor, ForeColor = Muted, SelectionBackColor = grid.BackgroundColor, SelectionForeColor = Muted,
                Alignment = DataGridViewContentAlignment.MiddleLeft
            };
            grid.DefaultCellStyle = new DataGridViewCellStyle {
                BackColor = Surface, ForeColor = TextColor, SelectionBackColor = Selection, SelectionForeColor = TextColor,
                Alignment = DataGridViewContentAlignment.MiddleLeft, Padding = new Padding(4, 0, 4, 0)
            };
            grid.ColumnHeadersHeightSizeMode = DataGridViewColumnHeadersHeightSizeMode.DisableResizing;
            grid.Columns.Add(new DataGridViewCheckBoxColumn { Name = "check", HeaderText = "选择" });
            grid.Columns.Add("version", "版本");
            grid.Columns.Add("plugin", "插件状态");
            grid.Columns.Add("path", "安装目录");
            grid.Columns.Add("state", "操作");
            grid.Columns["path"].AutoSizeMode = DataGridViewAutoSizeColumnMode.Fill;
            foreach (DataGridViewColumn column in grid.Columns) column.SortMode = DataGridViewColumnSortMode.NotSortable;
            grid.CellClick += delegate(object sender, DataGridViewCellEventArgs e) { Toggle(e.RowIndex); };
            grid.CellPainting += PaintChoice;
            grid.KeyDown += delegate(object sender, KeyEventArgs e) {
                if (e.KeyCode != Keys.Space || grid.CurrentRow == null) return;
                e.SuppressKeyPress = true;
                Toggle(grid.CurrentRow.Index);
            };
            Controls.Add(grid);
            status = Caption("", 22, 398, 768, 40);
            status.Anchor = AnchorStyles.Left | AnchorStyles.Bottom | AnchorStyles.Right;
            select = ActionButton("全选", 24, 443, 112, SelectAll);
            select.Anchor = AnchorStyles.Bottom | AnchorStyles.Left;
            apply = ActionButton("", 506, 443, 180, Apply);
            var close = ActionButton("关闭", 696, 443, 92, delegate { Close(); });
            apply.Anchor = close.Anchor = AnchorStyles.Bottom | AnchorStyles.Right;
            CancelButton = close;
            ResumeLayout();
            Shown += delegate {
                int unit = Math.Max(16, Font.Height);
                grid.ColumnHeadersHeight = unit * 2;
                grid.RowTemplate.Height = unit * 2;
                grid.Columns[0].Width = unit * 3;
                grid.Columns[1].Width = unit * 10;
                grid.Columns[2].Width = unit * 6;
                grid.Columns[4].Width = unit * 7;
                SetMode(false);
            };
        }

        private IEnumerable<DataGridViewRow> Rows { get { return grid.Rows.Cast<DataGridViewRow>(); } }
        private IEnumerable<DataGridViewRow> Eligible { get { return Rows.Where(r => ((Plugin)r.Tag).Eligible(uninstall)); } }
        private IEnumerable<DataGridViewRow> Checked { get { return Eligible.Where(r => (bool)r.Cells[0].Value); } }

        private void PaintChoice(object sender, DataGridViewCellPaintingEventArgs e)
        {
            if (e.RowIndex < 0 || e.ColumnIndex != 0) return;
            e.Paint(e.ClipBounds, DataGridViewPaintParts.All & ~DataGridViewPaintParts.ContentForeground);
            e.Handled = true;
            var host = (Plugin)grid.Rows[e.RowIndex].Tag;
            if (host == null || !host.Eligible(uninstall)) return;
            int size = Font.Height - 2;
            var box = new Rectangle(e.CellBounds.X + (e.CellBounds.Width - size) / 2,
                e.CellBounds.Y + (e.CellBounds.Height - size) / 2, size, size);
            if (true.Equals(e.Value))
            {
                using (var brush = new SolidBrush(Accent)) e.Graphics.FillRectangle(brush, box);
                ControlPaint.DrawMenuGlyph(e.Graphics, box, MenuGlyph.Checkmark, BackColor, Accent);
            }
            else using (var pen = new Pen(Muted)) e.Graphics.DrawRectangle(pen, box);
        }

        private void SetMode(bool removing)
        {
            uninstall = removing;
            install.BackColor = uninstall ? Surface : Selection;
            remove.BackColor = uninstall ? Selection : Surface;
            install.ForeColor = uninstall ? Muted : Accent;
            remove.ForeColor = uninstall ? Accent : Muted;
            install.FlatAppearance.BorderColor = uninstall ? grid.GridColor : Accent;
            remove.FlatAppearance.BorderColor = uninstall ? Accent : grid.GridColor;
            hint.Text = uninstall
                ? "卸载后，YomiFX 和其他客户端将无法连接所选版本。工程、脚本和 MCP 服务端保留。"
                : "请先保存工程并退出要处理的 AE 版本。更新或迁移时会备份原插件。";
            Reload(true);
        }

        private void Reload(bool modeChanged = false)
        {
            var choices = Eligible.ToDictionary(r => ((Plugin)r.Tag).Exe, r => (bool)r.Cells[0].Value, StringComparer.OrdinalIgnoreCase);
            var errors = new List<string>();
            var hosts = new List<Plugin>();
            try
            {
                foreach (var file in Plugin.FindHosts().Concat(custom).Distinct(StringComparer.OrdinalIgnoreCase))
                {
                    try { hosts.Add(new Plugin(file)); }
                    catch (Exception ex) { errors.Add(Plugin.Explain(ex)); }
                }
            }
            catch (Exception ex) { errors.Add(Plugin.Explain(ex)); }
            grid.Rows.Clear();
            foreach (var host in hosts.OrderByDescending(p => p.Name))
            {
                var row = grid.Rows[grid.Rows.Add()];
                row.Tag = host;
                bool check;
                if (modeChanged || !choices.TryGetValue(host.Exe, out check)) check = !uninstall && host.Tested;
                SetRow(row, check, null, false);
            }
            grid.ClearSelection();
            UpdateButtons();
            if (errors.Any()) ShowStatus(errors[0], true);
        }

        private void SetRow(DataGridViewRow row, bool check, string result, bool failed)
        {
            var host = (Plugin)row.Tag;
            bool enabled = host.Eligible(uninstall);
            row.Cells[0].Value = check && enabled;
            row.Cells[0].Style.ForeColor = enabled ? Accent : Muted;
            row.Cells[1].Value = host.Name;
            row.Cells[2].Value = host.Status;
            row.Cells[3].Value = host.Support;
            row.Cells[3].ToolTipText = host.Support;
            row.Cells[4].Value = result ?? (host.Problem != null ? "查看原因" : host.Running ? "运行中，先关闭" :
                !enabled ? "—" : !host.Tested ? "未验证版本" : uninstall ? "卸载" : host.Status == "需迁移" ? "迁移" : host.Present ? "更新" : "安装");
            row.Cells[4].ToolTipText = host.Problem ?? result ?? "";
            row.DefaultCellStyle.ForeColor = enabled ? TextColor : Muted;
            row.Cells[2].Style.ForeColor = host.Current ? Success : enabled ? TextColor : Muted;
            row.Cells[4].Style.ForeColor = failed || host.Problem != null ? Danger :
                result != null ? Success : !enabled ? Muted : uninstall ? Danger : Accent;
        }

        private void Toggle(int index)
        {
            if (index < 0) return;
            var row = grid.Rows[index];
            var host = (Plugin)row.Tag;
            if (host.Eligible(uninstall)) row.Cells[0].Value = !(bool)row.Cells[0].Value;
            UpdateButtons();
            if (host.Problem != null) ShowStatus(host.Problem, true);
            else if (host.Running) ShowStatus("请保存工程并关闭 " + host.Name + "，然后点击刷新。", false);
        }

        private void SelectAll(object sender, EventArgs e)
        {
            bool check = Checked.Count() < Eligible.Count();
            foreach (var row in Eligible) row.Cells[0].Value = check;
            UpdateButtons();
        }

        private void ShowStatus(string text, bool error)
        {
            status.ForeColor = error ? Danger : Muted;
            status.Text = text;
            status.AccessibleDescription = text;
        }

        private void UpdateButtons()
        {
            int total = Eligible.Count(), count = Checked.Count();
            select.Enabled = total > 0;
            select.Text = total > 0 && count == total ? "取消全选" : "全选";
            apply.Enabled = count > 0;
            apply.BackColor = count == 0 ? Surface : uninstall ? Danger : Accent;
            apply.ForeColor = BackColor;
            int updates = Checked.Count(r => ((Plugin)r.Tag).Status != "未安装");
            string verb = uninstall ? "卸载" : updates == 0 ? "安装" : updates == count ? "更新" : "安装与更新";
            apply.Text = count > 0 ? verb + " " + count + " 个版本" : verb;
            ShowStatus(!Rows.Any() ? "未找到 After Effects，请手动选择 AfterFX.exe。" :
                total > 0 ? "已选 " + count + " 个版本，共 " + total + " 个可选。" :
                Rows.Any(r => ((Plugin)r.Tag).Problem != null) ? "部分版本无法检查，请点击对应行查看原因。" :
                Rows.Any(r => ((Plugin)r.Tag).Running && (uninstall ? ((Plugin)r.Tag).Present : !((Plugin)r.Tag).Current))
                    ? "请退出对应的 AE 版本后点击刷新。" : uninstall ? "没有可卸载的插件。" : "所有版本都已安装当前插件。", false);
        }

        private void Browse(object sender, EventArgs e)
        {
            using (var dialog = new OpenFileDialog { Title = "选择 After Effects 主程序", Filter = "After Effects|AfterFX.exe" })
            {
                if (dialog.ShowDialog(this) != DialogResult.OK) return;
                try
                {
                    var host = new Plugin(dialog.FileName);
                    var row = Rows.FirstOrDefault(r => String.Equals(((Plugin)r.Tag).Exe, host.Exe, StringComparison.OrdinalIgnoreCase));
                    if (row == null)
                    {
                        custom.Add(host.Exe);
                        row = grid.Rows[grid.Rows.Add()];
                    }
                    row.Tag = host;
                    SetRow(row, !uninstall, null, false);
                    grid.CurrentCell = row.Cells[1];
                    grid.Focus();
                    UpdateButtons();
                }
                catch (Exception ex) { ShowStatus(Plugin.Explain(ex), true); }
            }
        }

        private void Apply(object sender, EventArgs e)
        {
            var selected = Checked.ToList();
            if (selected.Count == 0) return;
            if (uninstall)
            {
                var names = selected.Select(r => (Plugin)r.Tag).Select(h => h.Name + "   " + h.Support);
                if (MessageBox.Show(this, "确定从这些版本卸载 AE MCP 插件吗？\n\n" + String.Join("\n", names) +
                    "\n\n其他客户端也将无法连接这些版本。工程、脚本和 MCP 服务端保留。", "卸载 AE MCP 插件",
                    MessageBoxButtons.YesNo, MessageBoxIcon.Warning, MessageBoxDefaultButton.Button2) != DialogResult.Yes) return;
            }
            var failures = new List<string>();
            UseWaitCursor = true;
            try
            {
                foreach (var row in selected)
                {
                    var host = (Plugin)row.Tag;
                    try { SetRow(row, false, host.Apply(uninstall), false); }
                    catch (Exception ex)
                    {
                        host.Read();
                        var error = host.Name + "  " + Plugin.Explain(ex);
                        failures.Add(error);
                        SetRow(row, false, "未完成", true);
                        row.Cells[4].ToolTipText = error;
                    }
                }
            }
            finally { UseWaitCursor = false; }
            grid.ClearSelection();
            UpdateButtons();
            var count = selected.Count - failures.Count;
            ShowStatus(failures.Count > 0 ? count + " 个完成，" + failures.Count + " 个未完成。" + failures[0] :
                uninstall ? "已从 " + count + " 个版本卸载插件。" : count + " 个版本已完成。启动对应的 AE 即可连接。", failures.Count > 0);
            if (failures.Count > 0)
                MessageBox.Show(this, String.Join("\n\n", failures), "未完成的版本", MessageBoxButtons.OK, MessageBoxIcon.Warning);
        }

        [STAThread]
        private static int Main(string[] args)
        {
            if (args.Length > 0)
            {
                var utf8 = new System.Text.UTF8Encoding(false);
                Console.SetOut(new StreamWriter(Console.OpenStandardOutput(), utf8) { AutoFlush = true });
                Console.SetError(new StreamWriter(Console.OpenStandardError(), utf8) { AutoFlush = true });
                if (args.Length < 2 || (args[0] != "--install" && args[0] != "--uninstall"))
                {
                    Console.Error.WriteLine("Usage: Yueli-AE-MCP-Manager.exe --install|--uninstall <AfterFX.exe> [...]");
                    return 2;
                }
                int code = 0;
                foreach (var path in args.Skip(1).Distinct(StringComparer.OrdinalIgnoreCase))
                {
                    try { Console.WriteLine(path + "  " + new Plugin(path).Apply(args[0] == "--uninstall")); }
                    catch (Exception ex) { Console.Error.WriteLine(path + "  " + Plugin.Explain(ex)); code = 1; }
                }
                return code;
            }
            Application.EnableVisualStyles();
            Application.SetCompatibleTextRenderingDefault(false);
            Application.Run(new Manager());
            return 0;
        }
    }
}
