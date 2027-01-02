import UIKit

/// The top of 我的: who is signed in, their counts and bio, and the way to the accounts.
@MainActor
final class MineHeaderCell: UICollectionViewCell {
    var onAccount: (() -> Void)?
    /// A count tapped, by its title.
    var onStat: ((String) -> Void)?

    private let avatarView = AvatarBadgeView()
    private let iconView = UIImageView()
    private let nameLabel = UILabel()
    private let detailLabel = UILabel()
    private let bioLabel = UILabel()
    private let statsStack = UIStackView()
    private let accountButton = UIButton(configuration: .tinted())

    override init(frame: CGRect) {
        super.init(frame: frame)
        iconView.contentMode = .scaleAspectFit
        iconView.applyContinuousCorners(16)
        iconView.clipsToBounds = true
        avatarView.layer.cornerRadius = 34
        nameLabel.font = .systemFont(ofSize: 21, weight: .bold)
        nameLabel.textColor = Theme.textPrimary
        nameLabel.numberOfLines = 2
        detailLabel.font = Theme.Font.caption()
        detailLabel.textColor = Theme.textSecondary
        detailLabel.numberOfLines = 3
        bioLabel.font = Theme.Font.body()
        bioLabel.textColor = Theme.textPrimary
        bioLabel.numberOfLines = 0
        statsStack.spacing = 20
        accountButton.configuration?.cornerStyle = .capsule
        accountButton.addAction(UIAction { [weak self] _ in self?.onAccount?() }, for: .touchUpInside)

        let names = UIStackView(arrangedSubviews: [nameLabel, detailLabel])
        names.axis = .vertical
        names.spacing = 4
        let top = UIStackView(arrangedSubviews: [avatarView, iconView, names])
        top.spacing = 14
        top.alignment = .center
        let counts = UIStackView(arrangedSubviews: [statsStack, UIView()])
        let stack = UIStackView(arrangedSubviews: [top, counts, bioLabel, accountButton])
        stack.axis = .vertical
        stack.spacing = 12
        stack.translatesAutoresizingMaskIntoConstraints = false
        contentView.addSubview(stack)
        NSLayoutConstraint.activate([
            avatarView.widthAnchor.constraint(equalToConstant: 68),
            avatarView.heightAnchor.constraint(equalToConstant: 68),
            iconView.widthAnchor.constraint(equalToConstant: 60),
            iconView.heightAnchor.constraint(equalToConstant: 60),
            stack.topAnchor.constraint(equalTo: contentView.topAnchor, constant: 6),
            stack.leadingAnchor.constraint(equalTo: contentView.leadingAnchor),
            stack.trailingAnchor.constraint(equalTo: contentView.trailingAnchor),
            stack.bottomAnchor.constraint(equalTo: contentView.bottomAnchor, constant: -6),
        ])
    }

    required init?(coder: NSCoder) {
        fatalError("init(coder:) has not been implemented")
    }

    /// `icon` stands for a platform that gives no picture of the user.
    func configure(
        name: String, detail: String, bio: String, icon: ModeID?, avatar: URL?, accent: UIColor, account: String?,
        stats: [(count: Int64, title: String)] = []
    ) {
        nameLabel.text = name
        detailLabel.text = detail
        bioLabel.text = bio
        bioLabel.isHidden = bio.isEmpty
        iconView.isHidden = icon == nil
        avatarView.isHidden = icon != nil
        if let icon {
            ModeIcon.apply(icon, to: iconView)
        } else {
            avatarView.configure(name: name, mood: CoreMediaRepository.mood(seed: name), fontSize: 26, avatarURL: avatar)
        }
        accountButton.isHidden = account == nil
        accountButton.configuration?.title = account
        accountButton.configuration?.baseForegroundColor = accent
        accountButton.configuration?.baseBackgroundColor = accent
        statsStack.superview?.isHidden = stats.isEmpty
        statsStack.arrangedSubviews.forEach { $0.removeFromSuperview() }
        for stat in stats {
            let button = UIButton(type: .custom)
            let text = NSMutableAttributedString(string: Self.short(stat.count), attributes: [.font: UIFont.systemFont(ofSize: 17, weight: .bold), .foregroundColor: Theme.textPrimary])
            text.append(NSAttributedString(string: " \(stat.title)", attributes: [.font: Theme.Font.caption(), .foregroundColor: Theme.textSecondary]))
            button.setAttributedTitle(text, for: .normal)
            button.addAction(UIAction { [weak self] _ in self?.onStat?(stat.title) }, for: .touchUpInside)
            statsStack.addArrangedSubview(button)
        }
    }

    static func short(_ n: Int64) -> String {
        switch n {
        case 100_000_000...: return String(format: "%.1f亿", Double(n) / 100_000_000)
        case 10_000...: return String(format: "%.1f万", Double(n) / 10_000)
        default: return "\(n)"
        }
    }
}

/// A row that opens one of the platform's channels.
@MainActor
final class MineRowCell: UICollectionViewCell {
    private let titleLabel = UILabel()

    override init(frame: CGRect) {
        super.init(frame: frame)
        titleLabel.font = Theme.Font.cardTitle()
        titleLabel.textColor = Theme.textPrimary
        let chevron = UIImageView(image: UIImage(systemName: "chevron.right", withConfiguration: UIImage.SymbolConfiguration(pointSize: 13, weight: .semibold)))
        chevron.tintColor = Theme.textTertiary
        chevron.setContentHuggingPriority(.required, for: .horizontal)
        let stack = UIStackView(arrangedSubviews: [titleLabel, chevron])
        stack.alignment = .center
        stack.translatesAutoresizingMaskIntoConstraints = false
        contentView.backgroundColor = Theme.surface
        contentView.applyContinuousCorners(Theme.Radius.control)
        contentView.addSubview(stack)
        NSLayoutConstraint.activate([
            stack.topAnchor.constraint(equalTo: contentView.topAnchor, constant: 14),
            stack.leadingAnchor.constraint(equalTo: contentView.leadingAnchor, constant: 14),
            stack.trailingAnchor.constraint(equalTo: contentView.trailingAnchor, constant: -14),
            stack.bottomAnchor.constraint(equalTo: contentView.bottomAnchor, constant: -14),
        ])
        isAccessibilityElement = true
        accessibilityTraits = .button
    }

    required init?(coder: NSCoder) {
        fatalError("init(coder:) has not been implemented")
    }

    func configure(title: String) {
        titleLabel.text = title
        accessibilityLabel = title
    }
}

/// One choice among a few, across the page.
@MainActor
final class MineSegmentCell: UICollectionViewCell {
    private let control = UISegmentedControl()
    private var onPick: ((Int) -> Void)?

    override init(frame: CGRect) {
        super.init(frame: frame)
        control.addAction(UIAction { [weak self] _ in
            guard let self else { return }
            self.onPick?(self.control.selectedSegmentIndex)
        }, for: .valueChanged)
        control.translatesAutoresizingMaskIntoConstraints = false
        contentView.addSubview(control)
        NSLayoutConstraint.activate([
            control.topAnchor.constraint(equalTo: contentView.topAnchor, constant: 4),
            control.leadingAnchor.constraint(equalTo: contentView.leadingAnchor),
            control.trailingAnchor.constraint(equalTo: contentView.trailingAnchor),
            control.bottomAnchor.constraint(equalTo: contentView.bottomAnchor, constant: -4),
        ])
    }

    required init?(coder: NSCoder) {
        fatalError("init(coder:) has not been implemented")
    }

    func configure(titles: [String], selected: Int, onPick: @escaping (Int) -> Void) {
        control.removeAllSegments()
        for (i, title) in titles.enumerated() { control.insertSegment(withTitle: title, at: i, animated: false) }
        control.selectedSegmentIndex = selected
        self.onPick = onPick
    }
}

@MainActor
final class MineHeadingCell: UICollectionViewCell {
    let label = UILabel()

    override init(frame: CGRect) {
        super.init(frame: frame)
        label.font = Theme.Font.sectionTitle()
        label.textColor = Theme.textPrimary
        label.translatesAutoresizingMaskIntoConstraints = false
        contentView.addSubview(label)
        NSLayoutConstraint.activate([
            label.topAnchor.constraint(equalTo: contentView.topAnchor, constant: 6),
            label.leadingAnchor.constraint(equalTo: contentView.leadingAnchor),
            label.trailingAnchor.constraint(equalTo: contentView.trailingAnchor),
            label.bottomAnchor.constraint(equalTo: contentView.bottomAnchor),
        ])
    }

    required init?(coder: NSCoder) {
        fatalError("init(coder:) has not been implemented")
    }
}

/// Why a list is empty; a tap reads it again.
@MainActor
final class MineNoteCell: UICollectionViewCell {
    let label = UILabel()

    override init(frame: CGRect) {
        super.init(frame: frame)
        label.font = Theme.Font.body()
        label.textColor = Theme.textTertiary
        label.textAlignment = .center
        label.numberOfLines = 0
        label.translatesAutoresizingMaskIntoConstraints = false
        contentView.addSubview(label)
        NSLayoutConstraint.activate([
            label.topAnchor.constraint(equalTo: contentView.topAnchor, constant: 32),
            label.leadingAnchor.constraint(equalTo: contentView.leadingAnchor),
            label.trailingAnchor.constraint(equalTo: contentView.trailingAnchor),
            label.bottomAnchor.constraint(equalTo: contentView.bottomAnchor, constant: -32),
        ])
    }

    required init?(coder: NSCoder) {
        fatalError("init(coder:) has not been implemented")
    }
}
