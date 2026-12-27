import 'content_line.dart';
import 'source_lines.dart';

/// A `BEGIN:NAME` ... `END:NAME` block with its properties and nested blocks.
class Component {
  Component(this.name, {this.number = 0, List<ContentLine>? properties, List<Component>? children})
      : properties = properties ?? [],
        children = children ?? [];

  /// The component name in upper case, such as VEVENT.
  final String name;

  /// The line of its BEGIN, or 0 for a component built in code.
  final int number;

  final List<ContentLine> properties;
  final List<Component> children;

  /// Every property called [name], in file order.
  Iterable<ContentLine> all(String name) => properties.where((p) => p.name == name);

  /// The first property called [name], or null.
  ContentLine? first(String name) => all(name).firstOrNull;

  Iterable<Component> childrenNamed(String name) => children.where((c) => c.name == name);

  void add(String name, String value, [List<Parameter> parameters = const []]) =>
      properties.add(ContentLine(name, value, parameters: parameters));

  @override
  String toString() => '$name (${properties.length} properties, ${children.length} children)';
}

/// Builds the component tree from unfolded lines.
///
/// Problems do not stop the import: each one is added to [warnings] and the
/// line is skipped. A component that is never closed keeps what it read.
List<Component> readComponents(List<SourceLine> lines, List<String> warnings) {
  final roots = <Component>[];
  final open = <Component>[];
  for (final source in lines) {
    final ContentLine line;
    try {
      line = parseContentLine(source);
    } on ContentLineException catch (error) {
      warnings.add(error.toString());
      continue;
    }
    switch (line.name) {
      case 'BEGIN':
        final component = Component(line.value.trim().toUpperCase(), number: source.number);
        (open.isEmpty ? roots : open.last.children).add(component);
        open.add(component);
      case 'END':
        final name = line.value.trim().toUpperCase();
        final index = open.lastIndexWhere((c) => c.name == name);
        if (index < 0) {
          warnings.add('line ${source.number}: END:$name without BEGIN:$name');
          continue;
        }
        for (final unclosed in open.sublist(index + 1).reversed) {
          warnings.add('line ${unclosed.number}: ${unclosed.name} closed by END:$name');
        }
        open.removeRange(index, open.length);
      default:
        if (open.isEmpty) {
          warnings.add('line ${source.number}: ${line.name} outside any component');
        } else {
          open.last.properties.add(line);
        }
    }
  }
  for (final unclosed in open.reversed) {
    warnings.add('line ${unclosed.number}: ${unclosed.name} is never closed');
  }
  return roots;
}
