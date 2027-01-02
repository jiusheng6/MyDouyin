import UIKit

/// Signature MyDouyin navigation bar pill showing the active mode's official porcelain icon,
/// name, accent status dot, and disclosure chevron.
@MainActor
final class ModeSwitcherPill: UIControl {
    private let iconView = UIImageView()
    private let titleLabel = UILabel()
    private let accentDot = UIView()
    private let chevronView = UIImageView()

    override init(frame: CGRect) {
        super.init(frame: frame)
        setup()
    }

    required init?(coder: NSCoder) {
        fatalError("init(coder:) has not been implemented")
    }

    private func setup() {
        if #available(iOS 26.0, *) {
            backgroundColor = .clear
            layer.borderWidth = 0
        } else {
            backgroundColor = Theme.surface
            applyContinuousCorners(18)
            layer.borderWidth = 1.0 / UIScreen.main.scale
        }

        iconView.contentMode = .scaleAspectFit
        iconView.applyContinuousCorners(6)
        iconView.clipsToBounds = true
        iconView.translatesAutoresizingMaskIntoConstraints = false

        titleLabel.font = .systemFont(ofSize: 15, weight: .semibold)
        titleLabel.textColor = Theme.textPrimary
        titleLabel.translatesAutoresizingMaskIntoConstraints = false

        accentDot.layer.cornerRadius = 3
        accentDot.translatesAutoresizingMaskIntoConstraints = false

        let chevronConfig = UIImage.SymbolConfiguration(pointSize: 11, weight: .semibold)
        chevronView.image = UIImage(systemName: "chevron.down", withConfiguration: chevronConfig)
        chevronView.tintColor = Theme.textSecondary
        chevronView.translatesAutoresizingMaskIntoConstraints = false

        addSubview(iconView)
        addSubview(titleLabel)
        addSubview(accentDot)
        addSubview(chevronView)

        NSLayoutConstraint.activate([
            heightAnchor.constraint(equalToConstant: 36),

            iconView.leadingAnchor.constraint(equalTo: leadingAnchor, constant: 6),
            iconView.centerYAnchor.constraint(equalTo: centerYAnchor),
            iconView.widthAnchor.constraint(equalToConstant: 24),
            iconView.heightAnchor.constraint(equalToConstant: 24),

            titleLabel.leadingAnchor.constraint(equalTo: iconView.trailingAnchor, constant: 8),
            titleLabel.centerYAnchor.constraint(equalTo: centerYAnchor),

            accentDot.leadingAnchor.constraint(equalTo: titleLabel.trailingAnchor, constant: 6),
            accentDot.centerYAnchor.constraint(equalTo: centerYAnchor),
            accentDot.widthAnchor.constraint(equalToConstant: 6),
            accentDot.heightAnchor.constraint(equalToConstant: 6),

            chevronView.leadingAnchor.constraint(equalTo: accentDot.trailingAnchor, constant: 5),
            chevronView.trailingAnchor.constraint(equalTo: trailingAnchor, constant: -10),
            chevronView.centerYAnchor.constraint(equalTo: centerYAnchor),
        ])

        observeUserInterfaceStyleChange { view in
            view.updateBorder()
        }
        updateBorder()
    }

    override var isHighlighted: Bool {
        didSet {
            UIView.animate(withDuration: 0.14) {
                self.transform = self.isHighlighted ? CGAffineTransform(scaleX: 0.97, y: 0.97) : .identity
                self.alpha = self.isHighlighted ? 0.85 : 1.0
            }
        }
    }

    private func updateBorder() {
        layer.borderColor = Theme.hairline.resolvedColor(with: traitCollection).cgColor
    }

    func configure(mode: ModeID) {
        ModeIcon.apply(mode, to: iconView)
        titleLabel.text = mode.label
        accentDot.backgroundColor = Theme.accent(for: mode)
        accessibilityLabel = "当前模式 \(mode.label)，点击切换平台"
    }
}

/// Clean section header used inside compositional collection views.
@MainActor
final class ShelfSectionHeaderView: UICollectionReusableView {
    static let reuseId = "ShelfSectionHeaderView"

    private let titleLabel = UILabel()
    private let subtitleLabel = UILabel()
    private let actionButton = UIButton(type: .system)
    private var actionHandler: (() -> Void)?
    /// A second action, before the first.
    private let secondButton = UIButton(type: .system)
    private var secondHandler: (() -> Void)?

    override init(frame: CGRect) {
        super.init(frame: frame)

        titleLabel.font = Theme.Font.sectionTitle()
        titleLabel.textColor = Theme.textPrimary
        titleLabel.translatesAutoresizingMaskIntoConstraints = false

        subtitleLabel.font = Theme.Font.caption()
        subtitleLabel.textColor = Theme.textSecondary
        subtitleLabel.translatesAutoresizingMaskIntoConstraints = false

        actionButton.titleLabel?.font = .systemFont(ofSize: 13, weight: .medium)
        actionButton.addTarget(self, action: #selector(didTapAction), for: .touchUpInside)
        secondButton.titleLabel?.font = .systemFont(ofSize: 13, weight: .medium)
        secondButton.addAction(UIAction { [weak self] _ in self?.secondHandler?() }, for: .touchUpInside)

        let actions = UIStackView(arrangedSubviews: [secondButton, actionButton])
        actions.spacing = 16
        actions.translatesAutoresizingMaskIntoConstraints = false

        addSubview(titleLabel)
        addSubview(subtitleLabel)
        addSubview(actions)

        NSLayoutConstraint.activate([
            titleLabel.leadingAnchor.constraint(equalTo: leadingAnchor),
            titleLabel.topAnchor.constraint(equalTo: topAnchor, constant: 6),

            subtitleLabel.leadingAnchor.constraint(equalTo: titleLabel.trailingAnchor, constant: 8),
            subtitleLabel.firstBaselineAnchor.constraint(equalTo: titleLabel.firstBaselineAnchor),
            subtitleLabel.trailingAnchor.constraint(lessThanOrEqualTo: actions.leadingAnchor, constant: -8),

            actions.trailingAnchor.constraint(equalTo: trailingAnchor),
            actions.centerYAnchor.constraint(equalTo: titleLabel.centerYAnchor),
            titleLabel.bottomAnchor.constraint(equalTo: bottomAnchor, constant: -4),
        ])
    }

    required init?(coder: NSCoder) {
        fatalError("init(coder:) has not been implemented")
    }

    @objc private func didTapAction() {
        actionHandler?()
    }

    func configure(
        title: String, subtitle: String = "", actionTitle: String? = nil, accent: UIColor? = nil, onAction: (() -> Void)? = nil,
        secondTitle: String? = nil, onSecond: (() -> Void)? = nil
    ) {
        secondButton.isHidden = secondTitle == nil
        secondButton.setTitle(secondTitle, for: .normal)
        secondButton.setTitleColor(accent ?? Theme.textSecondary, for: .normal)
        secondHandler = onSecond
        titleLabel.text = title
        subtitleLabel.text = subtitle
        subtitleLabel.isHidden = subtitle.isEmpty
        actionHandler = onAction
        if let actionTitle {
            actionButton.isHidden = false
            actionButton.setTitle(actionTitle, for: .normal)
            actionButton.setTitleColor(accent ?? Theme.textSecondary, for: .normal)
        } else {
            actionButton.isHidden = true
        }
    }
}

/// Reusable horizontal selectable chip cell for channel strips and filters.
@MainActor
final class FilterChipCell: UICollectionViewCell {
    static let reuseId = "FilterChipCell"

    private let titleLabel = UILabel()
    private let dotView = UIView()
    private var stack = UIStackView()

    override init(frame: CGRect) {
        super.init(frame: frame)
        contentView.applyContinuousCorners(16)
        contentView.layer.borderWidth = 1.0 / UIScreen.main.scale

        dotView.layer.cornerRadius = 3
        dotView.isHidden = true
        dotView.translatesAutoresizingMaskIntoConstraints = false
        NSLayoutConstraint.activate([
            dotView.widthAnchor.constraint(equalToConstant: 6),
            dotView.heightAnchor.constraint(equalToConstant: 6),
        ])

        titleLabel.font = .systemFont(ofSize: 14, weight: .medium)
        titleLabel.textAlignment = .center

        stack = UIStackView(arrangedSubviews: [dotView, titleLabel])
        stack.axis = .horizontal
        stack.alignment = .center
        stack.spacing = 6
        stack.translatesAutoresizingMaskIntoConstraints = false
        contentView.addSubview(stack)

        NSLayoutConstraint.activate([
            stack.topAnchor.constraint(equalTo: contentView.topAnchor, constant: 7),
            stack.bottomAnchor.constraint(equalTo: contentView.bottomAnchor, constant: -7),
            stack.leadingAnchor.constraint(equalTo: contentView.leadingAnchor, constant: 14),
            stack.trailingAnchor.constraint(equalTo: contentView.trailingAnchor, constant: -14),
        ])
    }

    required init?(coder: NSCoder) {
        fatalError("init(coder:) has not been implemented")
    }

    func configure(title: String, selected: Bool, accent: UIColor, dotColor: UIColor? = nil, inkOnAccent: UIColor = .white) {
        titleLabel.text = title
        if let dotColor {
            dotView.isHidden = false
            dotView.backgroundColor = selected ? inkOnAccent : dotColor
        } else {
            dotView.isHidden = true
        }

        if selected {
            contentView.backgroundColor = accent
            contentView.layer.borderColor = UIColor.clear.cgColor
            titleLabel.textColor = inkOnAccent
            titleLabel.font = .systemFont(ofSize: 14, weight: .semibold)
        } else {
            contentView.backgroundColor = Theme.surface
            contentView.layer.borderColor = Theme.hairline.resolvedColor(with: traitCollection).cgColor
            titleLabel.textColor = Theme.textSecondary
            titleLabel.font = .systemFont(ofSize: 14, weight: .medium)
        }
    }
}

/// Crisp floating toast notification banner anchored near the bottom.
@MainActor
final class ToastPresenter {
    static func show(_ message: String, in viewController: UIViewController?) {
        guard let window = viewController?.view.window else { return }
        let pill = UIVisualEffectView(effect: UIBlurEffect(style: .systemChromeMaterial))
        pill.applyContinuousCorners(18)
        pill.clipsToBounds = true
        pill.layer.borderWidth = 1.0 / UIScreen.main.scale
        pill.layer.borderColor = Theme.hairlineStrong.resolvedColor(with: window.traitCollection).cgColor
        pill.translatesAutoresizingMaskIntoConstraints = false
        pill.alpha = 0
        pill.transform = CGAffineTransform(translationX: 0, y: 12)

        let label = UILabel()
        label.text = message
        label.font = .systemFont(ofSize: 13, weight: .medium)
        label.textColor = Theme.textPrimary
        label.numberOfLines = 2
        label.textAlignment = .center
        label.translatesAutoresizingMaskIntoConstraints = false
        pill.contentView.addSubview(label)

        window.addSubview(pill)
        NSLayoutConstraint.activate([
            label.topAnchor.constraint(equalTo: pill.contentView.topAnchor, constant: 10),
            label.bottomAnchor.constraint(equalTo: pill.contentView.bottomAnchor, constant: -10),
            label.leadingAnchor.constraint(equalTo: pill.contentView.leadingAnchor, constant: 16),
            label.trailingAnchor.constraint(equalTo: pill.contentView.trailingAnchor, constant: -16),

            pill.centerXAnchor.constraint(equalTo: window.centerXAnchor),
            pill.bottomAnchor.constraint(equalTo: window.safeAreaLayoutGuide.bottomAnchor, constant: -76),
            pill.widthAnchor.constraint(lessThanOrEqualTo: window.widthAnchor, constant: -48),
        ])

        UIView.animate(withDuration: 0.24, delay: 0, options: [.curveEaseOut]) {
            pill.alpha = 1
            pill.transform = .identity
        }
        UIView.animate(withDuration: 0.22, delay: 1.8, options: [.curveEaseIn]) {
            pill.alpha = 0
            pill.transform = CGAffineTransform(translationX: 0, y: 8)
        } completion: { _ in
            pill.removeFromSuperview()
        }
    }
}

/// A vertical gradient that is its own layer, so Auto Layout keeps it the size of
/// whatever it is pinned to. A bare CAGradientLayer framed from another view's bounds
/// goes stale when that view resizes in a later pass (the long player's scrim stayed at
/// the old 16:9 stage height and left a dark band across 4:3 and vertical videos).
@MainActor
final class GradientView: UIView {
    override class var layerClass: AnyClass { CAGradientLayer.self }

    var gradientLayer: CAGradientLayer { layer as! CAGradientLayer }

    init(colors: [UIColor] = [], locations: [NSNumber]? = nil) {
        super.init(frame: .zero)
        isUserInteractionEnabled = false
        backgroundColor = .clear
        translatesAutoresizingMaskIntoConstraints = false
        gradientLayer.startPoint = CGPoint(x: 0.5, y: 0.0)
        gradientLayer.endPoint = CGPoint(x: 0.5, y: 1.0)
        gradientLayer.colors = colors.map(\.cgColor)
        gradientLayer.locations = locations
    }

    required init?(coder: NSCoder) {
        fatalError("init(coder:) has not been implemented")
    }

    func pin(to view: UIView) {
        NSLayoutConstraint.activate([
            topAnchor.constraint(equalTo: view.topAnchor),
            leadingAnchor.constraint(equalTo: view.leadingAnchor),
            trailingAnchor.constraint(equalTo: view.trailingAnchor),
            bottomAnchor.constraint(equalTo: view.bottomAnchor),
        ])
    }
}

/// Self-sizing wrapping chip strip on narrow and wide widths alike; a chip wider than the strip is cut short.
@MainActor
final class ChipFlowView: UIView {
    private var chipLabels: [UILabel] = []
    private let horizontalSpacing: CGFloat = 6
    private let verticalSpacing: CGFloat = 6
    private var lastLayoutWidth: CGFloat = 0

    func configure(chips: [String], font: UIFont = Theme.Font.meta(), radius: CGFloat = Theme.Radius.badge) {
        chipLabels.forEach { $0.removeFromSuperview() }
        chipLabels.removeAll()

        for text in chips {
            let label = InsetChipLabel()
            label.text = text
            label.font = font
            label.textColor = Theme.textSecondary
            label.backgroundColor = Theme.surfaceElevated
            label.applyContinuousCorners(radius)
            label.clipsToBounds = true
            addSubview(label)
            chipLabels.append(label)
        }
        setNeedsLayout()
        invalidateIntrinsicContentSize()
    }

    override func layoutSubviews() {
        super.layoutSubviews()
        let width = bounds.width
        guard width > 0 else { return }

        var x: CGFloat = 0
        var y: CGFloat = 0
        var rowHeight: CGFloat = 0

        for label in chipLabels {
            let size = label.intrinsicContentSize
            let clampedWidth = min(size.width, width)
            if x > 0 && x + clampedWidth > width {
                x = 0
                y += rowHeight + verticalSpacing
                rowHeight = 0
            }
            label.frame = CGRect(x: x, y: y, width: clampedWidth, height: size.height)
            x += clampedWidth + horizontalSpacing
            rowHeight = max(rowHeight, size.height)
        }

        if abs(width - lastLayoutWidth) > 0.5 {
            lastLayoutWidth = width
            invalidateIntrinsicContentSize()
        }
    }

    override func sizeThatFits(_ size: CGSize) -> CGSize {
        let targetWidth = size.width > 0 ? size.width : (bounds.width > 0 ? bounds.width : 310)
        return CGSize(width: targetWidth, height: computedHeight(forWidth: targetWidth))
    }

    override var intrinsicContentSize: CGSize {
        let width = bounds.width > 0 ? bounds.width : 310
        return CGSize(width: UIView.noIntrinsicMetric, height: computedHeight(forWidth: width))
    }

    private func computedHeight(forWidth width: CGFloat) -> CGFloat {
        var x: CGFloat = 0
        var y: CGFloat = 0
        var rowHeight: CGFloat = 0

        for label in chipLabels {
            let size = label.intrinsicContentSize
            let clampedWidth = min(size.width, width)
            if x > 0 && x + clampedWidth > width {
                x = 0
                y += rowHeight + verticalSpacing
                rowHeight = 0
            }
            x += clampedWidth + horizontalSpacing
            rowHeight = max(rowHeight, size.height)
        }
        return chipLabels.isEmpty ? 0 : y + rowHeight
    }
}

@MainActor
private final class InsetChipLabel: UILabel {
    private let insets = UIEdgeInsets(top: 4, left: 8, bottom: 4, right: 8)

    override func drawText(in rect: CGRect) {
        super.drawText(in: rect.inset(by: insets))
    }

    override var intrinsicContentSize: CGSize {
        let base = super.intrinsicContentSize
        return CGSize(
            width: base.width + insets.left + insets.right,
            height: base.height + insets.top + insets.bottom
        )
    }
}
