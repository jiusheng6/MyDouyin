import UIKit
import UniformTypeIdentifiers

/// Export and import of a backup file (#1110): export hands the file to the share sheet (存储到
/// 文件, AirDrop, 微信), import opens it from the Files picker. The file is the desktop's own.
@MainActor
final class BackupTransfer: NSObject, UIDocumentPickerDelegate {
    private let file: BackupFile
    private let store: AppStore
    private weak var presenter: UIViewController?
    /// The picker holds its delegate weakly; this keeps the one on screen alive.
    private static var pending: BackupTransfer?

    private init(file: BackupFile, store: AppStore, presenter: UIViewController) {
        self.file = file
        self.store = store
        self.presenter = presenter
    }

    /// 导出 or 导入 for `file`, anchored on `sourceView` on iPad.
    static func present(_ file: BackupFile, store: AppStore, from presenter: UIViewController, sourceView: UIView) {
        let sheet = UIAlertController(
            title: "\(file.title)备份",
            message: "和桌面端用同一种文件，在电脑和手机之间互相导入导出",
            preferredStyle: .actionSheet
        )
        sheet.addAction(UIAlertAction(title: "导出\(file.title)", style: .default) { _ in
            exportFile(file, store: store, from: presenter, sourceView: sourceView)
        })
        sheet.addAction(UIAlertAction(title: "导入\(file.title)", style: .default) { _ in
            importFile(file, store: store, from: presenter)
        })
        sheet.addAction(UIAlertAction(title: "取消", style: .cancel))
        sheet.popoverPresentationController?.sourceView = sourceView
        sheet.popoverPresentationController?.sourceRect = sourceView.bounds
        presenter.present(sheet, animated: true)
    }

    static func exportFile(_ file: BackupFile, store: AppStore, from presenter: UIViewController, sourceView: UIView) {
        Task {
            do {
                let data = try await store.exportBackup(file)
                let url = FileManager.default.temporaryDirectory.appendingPathComponent(fileName(file, at: Date()))
                try data.write(to: url, options: .atomic)
                let activity = UIActivityViewController(activityItems: [url], applicationActivities: nil)
                activity.popoverPresentationController?.sourceView = sourceView
                activity.popoverPresentationController?.sourceRect = sourceView.bounds
                presenter.present(activity, animated: true)
            } catch {
                ToastPresenter.show("导出失败：\(error.localizedDescription)", in: presenter)
            }
        }
    }

    static func importFile(_ file: BackupFile, store: AppStore, from presenter: UIViewController) {
        let transfer = BackupTransfer(file: file, store: store, presenter: presenter)
        let picker = UIDocumentPickerViewController(forOpeningContentTypes: [.json], asCopy: true)
        picker.delegate = transfer
        pending = transfer
        presenter.present(picker, animated: true)
    }

    /// The desktop's name for the file: `MyLive-follows-20261220-0130.json`.
    static func fileName(_ file: BackupFile, at date: Date) -> String {
        let formatter = DateFormatter()
        formatter.locale = Locale(identifier: "en_US_POSIX")
        formatter.dateFormat = "yyyyMMdd-HHmm"
        return "\(file.fileStem)-\(formatter.string(from: date)).json"
    }

    /// What an import did, in a toast.
    static func summary(_ result: CoreBackupImportResult, file: BackupFile) -> String {
        switch file {
        case .liveFollows:
            return "已导入 \(result.added) 个直播间（跳过重复 \(result.skipped) 个）"
        case .hongguoTrack:
            return "已导入红果追剧：新增 \(result.added) 部，更新进度 \(result.updated) 部"
        }
    }

    func documentPicker(_ controller: UIDocumentPickerViewController, didPickDocumentsAt urls: [URL]) {
        Self.pending = nil
        guard let url = urls.first else { return }
        let file = file, store = store
        Task { [weak presenter] in
            do {
                let data = try Data(contentsOf: url)
                let result = try await store.importBackup(file, data: data)
                ToastPresenter.show(Self.summary(result, file: file), in: presenter)
            } catch {
                ToastPresenter.show("导入失败：\(error.localizedDescription)", in: presenter)
            }
        }
    }

    func documentPickerWasCancelled(_ controller: UIDocumentPickerViewController) {
        Self.pending = nil
    }
}
