import 'dart:math' as math;
import 'package:flutter/material.dart';
import 'package:flutter/semantics.dart';

/// Anchored popup menu button whose surface and menu items fade and scale as a single synchronized unit.
class AppPopupMenuButton<T> extends StatefulWidget {
  const AppPopupMenuButton({
    super.key,
    required this.itemBuilder,
    this.initialValue,
    this.onSelected,
    this.onCanceled,
    this.tooltip,
    this.elevation,
    this.padding,
    this.child,
    this.icon,
    this.offset = Offset.zero,
    this.enabled = true,
    this.shape,
    this.color,
    this.surfaceTintColor,
    this.constraints,
    this.position = PopupMenuPosition.over,
  });

  final PopupMenuItemBuilder<T> itemBuilder;
  final T? initialValue;
  final PopupMenuItemSelected<T>? onSelected;
  final PopupMenuCanceled? onCanceled;
  final String? tooltip;
  final double? elevation;
  final EdgeInsetsGeometry? padding;
  final Widget? child;
  final Widget? icon;
  final Offset offset;
  final bool enabled;
  final ShapeBorder? shape;
  final Color? color;
  final Color? surfaceTintColor;
  final BoxConstraints? constraints;
  final PopupMenuPosition position;

  @override
  State<AppPopupMenuButton<T>> createState() => _AppPopupMenuButtonState<T>();
}

class _AppPopupMenuButtonState<T> extends State<AppPopupMenuButton<T>> {
  void _showMenu() {
    final button = context.findRenderObject()! as RenderBox;
    final overlay = Navigator.of(context).overlay!.context.findRenderObject()! as RenderBox;
    final verticalOffset = widget.position == PopupMenuPosition.under
        ? Offset(0, button.size.height) + widget.offset
        : widget.offset;

    final anchorRect = Rect.fromPoints(
      button.localToGlobal(verticalOffset, ancestor: overlay),
      button.localToGlobal(
        button.size.bottomRight(Offset.zero) + verticalOffset,
        ancestor: overlay,
      ),
    );

    final items = widget.itemBuilder(context);
    if (items.isEmpty) return;

    final popupTheme = PopupMenuTheme.of(context);
    final route = _UnifiedPopupMenuRoute<T>(
      items: items,
      anchorRect: anchorRect,
      openUnderAnchor: widget.position == PopupMenuPosition.under,
      elevation: widget.elevation ?? popupTheme.elevation ?? 6,
      color: widget.color ?? popupTheme.color,
      surfaceTintColor: widget.surfaceTintColor ?? popupTheme.surfaceTintColor,
      shape: widget.shape ??
          popupTheme.shape ??
          RoundedRectangleBorder(borderRadius: BorderRadius.circular(12)),
      constraints: widget.constraints,
      barrierLabel: MaterialLocalizations.of(context).modalBarrierDismissLabel,
      capturedThemes: InheritedTheme.capture(
        from: context,
        to: Navigator.of(context).context,
      ),
    );

    Navigator.of(context, rootNavigator: false).push<T>(route).then((value) {
      if (!mounted) return;
      if (value != null) {
        widget.onSelected?.call(value);
      } else {
        widget.onCanceled?.call();
      }
    });
  }

  @override
  Widget build(BuildContext context) {
    if (widget.child != null) {
      final inkWell = InkWell(
        onTap: widget.enabled ? _showMenu : null,
        canRequestFocus: widget.enabled,
        borderRadius: BorderRadius.circular(16),
        child: widget.child,
      );
      if (widget.tooltip != null && widget.tooltip!.isNotEmpty) {
        return Tooltip(
          message: widget.tooltip,
          child: inkWell,
        );
      }
      return inkWell;
    }

    return IconButton(
      icon: widget.icon ?? const Icon(Icons.more_vert),
      tooltip: widget.tooltip,
      padding: widget.padding ?? const EdgeInsets.all(8.0),
      constraints: widget.padding == EdgeInsets.zero ? const BoxConstraints() : null,
      onPressed: widget.enabled ? _showMenu : null,
    );
  }
}

class _UnifiedPopupMenuRoute<T> extends PopupRoute<T> {
  _UnifiedPopupMenuRoute({
    required this.items,
    required this.anchorRect,
    required this.openUnderAnchor,
    required this.elevation,
    required this.shape,
    required this.capturedThemes,
    required String barrierLabel,
    this.color,
    this.surfaceTintColor,
    this.constraints,
  }) : _barrierLabel = barrierLabel;

  final List<PopupMenuEntry<T>> items;
  final Rect anchorRect;
  final bool openUnderAnchor;
  final double elevation;
  final Color? color;
  final Color? surfaceTintColor;
  final ShapeBorder shape;
  final BoxConstraints? constraints;
  final CapturedThemes capturedThemes;
  final String _barrierLabel;

  @override
  Duration get transitionDuration => const Duration(milliseconds: 120);

  @override
  Duration get reverseTransitionDuration => const Duration(milliseconds: 90);

  @override
  bool get barrierDismissible => true;

  @override
  Color? get barrierColor => null;

  @override
  String get barrierLabel => _barrierLabel;

  @override
  Widget buildPage(
    BuildContext context,
    Animation<double> animation,
    Animation<double> secondaryAnimation,
  ) {
    final menuCard = Material(
      color: color ?? Theme.of(context).colorScheme.surfaceContainerLow,
      surfaceTintColor: surfaceTintColor ?? Colors.transparent,
      elevation: elevation,
      shape: shape,
      clipBehavior: Clip.antiAlias,
      child: Semantics(
        scopesRoute: true,
        namesRoute: true,
        explicitChildNodes: true,
        role: SemanticsRole.menu,
        label: MaterialLocalizations.of(context).popupMenuLabel,
        child: SingleChildScrollView(
          padding: const EdgeInsets.symmetric(vertical: 8),
          child: IntrinsicWidth(
            stepWidth: 56.0,
            child: ListBody(children: items),
          ),
        ),
      ),
    );

    final animatedMenu = AnimatedBuilder(
      animation: animation,
      child: menuCard,
      builder: (context, child) {
        final curve = animation.status == AnimationStatus.reverse
            ? Curves.easeInCubic
            : Curves.easeOutCubic;
        final progress = curve.transform(animation.value.clamp(0.0, 1.0));
        return Opacity(
          opacity: progress,
          child: Transform.scale(
            scale: 0.96 + (0.04 * progress),
            alignment: Alignment.topCenter,
            child: child,
          ),
        );
      },
    );

    return MediaQuery.removePadding(
      context: context,
      removeTop: true,
      removeBottom: true,
      removeLeft: true,
      removeRight: true,
      child: Builder(
        builder: (context) => CustomSingleChildLayout(
          delegate: _UnifiedPopupMenuLayoutDelegate(
            anchorRect: anchorRect,
            openUnderAnchor: openUnderAnchor,
            customConstraints: constraints,
          ),
          child: capturedThemes.wrap(animatedMenu),
        ),
      ),
    );
  }

  @override
  Widget buildTransitions(
    BuildContext context,
    Animation<double> animation,
    Animation<double> secondaryAnimation,
    Widget child,
  ) {
    return child;
  }
}

class _UnifiedPopupMenuLayoutDelegate extends SingleChildLayoutDelegate {
  _UnifiedPopupMenuLayoutDelegate({
    required this.anchorRect,
    required this.openUnderAnchor,
    this.customConstraints,
  });

  final Rect anchorRect;
  final bool openUnderAnchor;
  final BoxConstraints? customConstraints;

  static const double _screenMargin = 8.0;

  @override
  BoxConstraints getConstraintsForChild(BoxConstraints constraints) {
    final safeMaxWidth = math.max(112.0, constraints.maxWidth - (_screenMargin * 2));
    final safeMaxHeight = math.max(48.0, constraints.maxHeight - (_screenMargin * 2));

    final minWidth = math.min(
      safeMaxWidth,
      math.max(112.0, customConstraints?.minWidth ?? 0.0),
    );
    final maxWidth = customConstraints != null && customConstraints!.maxWidth.isFinite
        ? math.min(safeMaxWidth, math.max(minWidth, customConstraints!.maxWidth))
        : safeMaxWidth;
    final minHeight = math.min(safeMaxHeight, customConstraints?.minHeight ?? 0.0);
    final maxHeight = customConstraints != null && customConstraints!.maxHeight.isFinite
        ? math.min(safeMaxHeight, math.max(minHeight, customConstraints!.maxHeight))
        : safeMaxHeight;

    return BoxConstraints(
      minWidth: minWidth,
      maxWidth: maxWidth,
      minHeight: minHeight,
      maxHeight: maxHeight,
    );
  }

  @override
  Offset getPositionForChild(Size size, Size childSize) {
    var x = anchorRect.left;
    if (x + childSize.width > size.width - _screenMargin) {
      x = anchorRect.right - childSize.width;
    }
    x = x.clamp(
      _screenMargin,
      math.max(_screenMargin, size.width - childSize.width - _screenMargin),
    );

    var y = anchorRect.top;
    if (!openUnderAnchor && y + childSize.height > size.height - _screenMargin) {
      y = anchorRect.bottom - childSize.height;
    }
    y = y.clamp(
      _screenMargin,
      math.max(_screenMargin, size.height - childSize.height - _screenMargin),
    );

    return Offset(x, y);
  }

  @override
  bool shouldRelayout(_UnifiedPopupMenuLayoutDelegate oldDelegate) {
    return anchorRect != oldDelegate.anchorRect ||
        openUnderAnchor != oldDelegate.openUnderAnchor ||
        customConstraints != oldDelegate.customConstraints;
  }
}
